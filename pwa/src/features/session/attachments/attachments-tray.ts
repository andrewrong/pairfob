// The in-memory attachment tray: picked images are compressed and uploaded one
// at a time; each returned path goes into the draft. Nothing is persisted and
// nothing is sent. A failed image stays until it is retried (from the start)
// or removed.
export const TRAY_MAX_ITEMS = 4;

export type TrayItem = Readonly<{
  id: number;
  name: string;
  thumb: string;
  status: "preparing" | "uploading" | "failed";
  percent: number;
  error: string;
}>;

export type TrayDeps = {
  compress: (file: File) => Promise<File>;
  upload: (file: File, onProgress: (sent: number, total: number) => void) => Promise<string>;
  /** Puts the path into the draft at the caret; false when it does not fit. */
  insert: (path: string) => boolean;
  /** Identity of the pane an upload belongs to; null when none is live. */
  scopeKey: () => string | null;
  thumbnail: (file: File) => string;
  revoke: (url: string) => void;
};

type Entry = { item: TrayItem; file: File; scope: string | null };

function reason(error: unknown): string {
  return error instanceof Error && error.message ? error.message : "上传失败";
}

export function createTray(deps: TrayDeps) {
  let entries: Entry[] = [];
  let snapshot: readonly TrayItem[] = [];
  let nextId = 1;
  let running = false;
  const queue: Entry[] = [];
  const listeners = new Set<() => void>();

  const publish = () => {
    snapshot = entries.map((e) => e.item);
    listeners.forEach((listener) => listener());
  };
  const patch = (entry: Entry, change: Partial<TrayItem>) => {
    entry.item = { ...entry.item, ...change };
    publish();
  };
  const drop = (entry: Entry) => {
    entries = entries.filter((e) => e !== entry);
    deps.revoke(entry.item.thumb);
    publish();
  };

  async function process(entry: Entry): Promise<void> {
    try {
      patch(entry, { status: "preparing", percent: 0, error: "" });
      const file = await deps.compress(entry.file);
      patch(entry, { status: "uploading" });
      const path = await deps.upload(file, (sent, total) => patch(entry, { percent: total ? Math.round((sent / total) * 100) : 100 }));
      if (deps.scopeKey() !== entry.scope) throw new Error("已切换到其他窗格，路径未插入");
      if (!deps.insert(path)) throw new Error("输入框放不下这条路径");
      drop(entry);
    } catch (error) {
      patch(entry, { status: "failed", error: reason(error) });
    }
  }

  async function drain(): Promise<void> {
    if (running) return;
    running = true;
    try {
      for (let entry = queue.shift(); entry; entry = queue.shift()) {
        if (entries.includes(entry)) await process(entry);
      }
    } finally {
      running = false;
    }
  }

  return {
    items: (): readonly TrayItem[] => snapshot,
    subscribe(listener: () => void): () => void {
      listeners.add(listener);
      return () => { listeners.delete(listener); };
    },
    add(files: readonly File[]): void {
      const room = Math.max(0, TRAY_MAX_ITEMS - entries.length);
      for (const file of files.slice(0, room)) {
        const item: TrayItem = { id: nextId++, name: file.name, thumb: deps.thumbnail(file), status: "preparing", percent: 0, error: "" };
        const entry: Entry = { item, file, scope: deps.scopeKey() };
        entries.push(entry);
        queue.push(entry);
      }
      publish();
      void drain();
    },
    retry(id: number): void {
      const entry = entries.find((e) => e.item.id === id && e.item.status === "failed");
      if (!entry) return;
      entry.scope = deps.scopeKey();
      patch(entry, { status: "preparing", percent: 0, error: "" });
      queue.push(entry);
      void drain();
    },
    remove(id: number): void {
      const entry = entries.find((e) => e.item.id === id);
      if (entry) drop(entry);
    },
  };
}

export type Tray = ReturnType<typeof createTray>;
