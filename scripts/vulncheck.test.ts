import { chmodSync, copyFileSync, cpSync, existsSync, mkdirSync, mkdtempSync, readFileSync, writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { beforeAll, describe, expect, test } from "bun:test";

// Offline: a fake `go` on PATH "installs" a fake govulncheck into GOBIN.
const fakeGo = `#!/bin/sh
printf 'go %s\\n' "$*" >>"$FAKE_LOG"
[ "$1" = install ] || exit 0
printf '%s\\n' "$GOBIN" >"$FAKE_GOBIN_LOG"
if [ "\${FAKE_INSTALL_EXIT:-0}" != 0 ]; then
  echo "fake install error: proxy.example.com unreachable" >&2
  exit "$FAKE_INSTALL_EXIT"
fi
cat >"$GOBIN/govulncheck" <<'TOOL'
#!/bin/sh
printf 'govulncheck %s\\n' "$*" >>"$FAKE_LOG"
echo "fake govulncheck report"
exit "\${FAKE_VULN_EXIT:-0}"
TOOL
chmod +x "$GOBIN/govulncheck"
`;

function executable(path: string, body: string): void {
  writeFileSync(path, body);
  chmodSync(path, 0o755);
}

function baseEnv(dir: string): Record<string, string> {
  return {
    HOME: dir,
    TMPDIR: dir,
    PATH: `${join(dir, "bin")}:${process.env.PATH ?? "/usr/bin:/bin"}`,
    FAKE_LOG: join(dir, "calls.log"),
    FAKE_GOBIN_LOG: join(dir, "gobin.log"),
    GIT_CONFIG_GLOBAL: "/dev/null",
    GIT_CONFIG_NOSYSTEM: "1",
    GIT_AUTHOR_NAME: "t",
    GIT_AUTHOR_EMAIL: "t@example.com",
    GIT_COMMITTER_NAME: "t",
    GIT_COMMITTER_EMAIL: "t@example.com",
  };
}

// One repository shared by all cases: main plus one branch per kind of change.
let repo = "";
const changes = { unrelated: "notes.txt", gomod: "go.mod", gosum: "go.sum", mise: "mise.toml" };

function git(...args: string[]): void {
  const proc = Bun.spawnSync(["git", "-C", repo, ...args], { env: baseEnv(repo), stderr: "pipe" });
  if (proc.exitCode !== 0) throw new Error(`git ${args.join(" ")}: ${proc.stderr.toString()}`);
}

beforeAll(() => {
  repo = mkdtempSync(join(tmpdir(), "pairfob-vulncheck-"));
  mkdirSync(join(repo, "bin"));
  mkdirSync(join(repo, "scripts"));
  executable(join(repo, "bin/go"), fakeGo);
  git("init", "-q", "-b", "main");
  for (const file of Object.values(changes)) writeFileSync(join(repo, file), "base\n");
  git("add", ...Object.values(changes));
  git("commit", "-qm", "base");
  for (const [branch, file] of Object.entries(changes)) {
    git("checkout", "-q", "-b", branch, "main");
    writeFileSync(join(repo, file), "changed\n");
    git("commit", "-qam", branch);
  }
});

type Result = { exit: number; output: string; summary: string };

function check(branch: keyof typeof changes, env: Record<string, string>): Result {
  git("checkout", "-q", branch);
  copyFileSync(join(import.meta.dir, "vulncheck.sh"), join(repo, "scripts/vulncheck.sh"));
  const summaryFile = join(repo, "summary.md");
  writeFileSync(summaryFile, "");
  const proc = Bun.spawnSync(["bash", join(repo, "scripts/vulncheck.sh")], {
    env: { ...baseEnv(repo), GITHUB_ACTIONS: "true", GITHUB_STEP_SUMMARY: summaryFile, ...env },
    stdout: "pipe",
    stderr: "pipe",
  });
  return {
    exit: proc.exitCode ?? 1,
    output: proc.stdout.toString() + proc.stderr.toString(),
    summary: readFileSync(summaryFile, "utf8"),
  };
}

const found = { FAKE_VULN_EXIT: "3" };

describe("vulncheck", () => {
  // covers: A1
  test("unrelated change warns", () => {
    const got = check("unrelated", { ...found, PAIRFOB_VULNCHECK_BASE: "main" });
    expect(got.exit).toBe(0);
    expect(got.output).toContain("fake govulncheck report");
    expect(got.output).toMatch(/^::warning::/m);
    expect(got.output).not.toContain("::error::");
    expect(got.summary).toContain("发现漏洞");
    expect(got.summary).toContain("fake govulncheck report");

    const calls = readFileSync(join(repo, "calls.log"), "utf8");
    expect(calls).toContain("go install golang.org/x/vuln/cmd/govulncheck@v1.7.0");
    expect(calls).toContain("govulncheck ./...");
    expect(existsSync(readFileSync(join(repo, "gobin.log"), "utf8").trim())).toBe(false);
  });

  // covers: A2
  test("dependency change blocks", () => {
    for (const branch of ["gomod", "gosum", "mise"] as const) {
      const got = check(branch, { ...found, PAIRFOB_VULNCHECK_BASE: "main" });
      expect(got.exit, branch).not.toBe(0);
      expect(got.output, branch).toMatch(/^::error::/m);
      expect(got.output, branch).not.toContain("::warning::");
      expect(got.summary, branch).toContain("发现漏洞");
    }
  });

  // covers: A3
  test("no base blocks", () => {
    for (const env of [found, { ...found, PAIRFOB_VULNCHECK_BASE: "" }]) {
      const got = check("unrelated", env);
      expect(got.exit).not.toBe(0);
      expect(got.output).toMatch(/^::error::/m);
    }
    // Local run: no GitHub variables at all.
    const local = check("unrelated", { ...found, GITHUB_ACTIONS: "", GITHUB_STEP_SUMMARY: "" });
    expect(local.exit).not.toBe(0);
    expect(local.output).toContain("发现漏洞");
    expect(local.output).not.toContain("::error::");
    expect(check("unrelated", {}).exit).toBe(0);
  });

  // covers: A4
  test("tool failure is distinct", () => {
    const failures = [{ FAKE_VULN_EXIT: "1" }, { FAKE_VULN_EXIT: "2" }, { FAKE_INSTALL_EXIT: "1" }];
    for (const failure of failures) {
      const name = JSON.stringify(failure);
      const warned = check("unrelated", { ...failure, PAIRFOB_VULNCHECK_BASE: "main" });
      expect(warned.exit, name).toBe(0);
      expect(warned.output, name).toMatch(/^::warning::.*这次没有查成，不代表没有漏洞/m);
      const blocked = check("gomod", { ...failure, PAIRFOB_VULNCHECK_BASE: "main" });
      expect(blocked.exit, name).not.toBe(0);
      expect(blocked.output, name).toMatch(/^::error::.*这次没有查成，不代表没有漏洞/m);
      for (const got of [warned, blocked]) {
        expect(got.summary, name).toContain("这次没有查成，不代表没有漏洞");
        expect(got.summary, name).not.toContain("发现漏洞");
        expect(got.summary, name).toContain("FAKE_INSTALL_EXIT" in failure ? "fake install error" : "fake govulncheck report");
      }
    }
  });

  // covers: A5
  test("unresolvable base blocks", () => {
    const got = check("unrelated", { ...found, PAIRFOB_VULNCHECK_BASE: "0123456789012345678901234567890123456789" });
    expect(got.exit).not.toBe(0);
    expect(got.output).toMatch(/^::error::/m);
    expect(got.output).toContain("无法与 PR 基线比较");
    expect(got.summary).toContain("无法与 PR 基线比较");
  });
});

describe("verify-go", () => {
  // covers: A6
  test("verify-go runs vulncheck last", () => {
    // The real gate and vulncheck scripts, with every tool and the PWA embed faked.
    const dir = mkdtempSync(join(tmpdir(), "pairfob-verify-go-"));
    cpSync(import.meta.dir, join(dir, "scripts"), { recursive: true });
    cpSync(join(import.meta.dir, "../plugin/herdr"), join(dir, "plugin/herdr"), { recursive: true });
    writeFileSync(join(dir, "scripts/embed-pwa.sh"), "");
    mkdirSync(join(dir, "bin"));
    executable(join(dir, "bin/go"), fakeGo);
    for (const tool of ["gofmt", "jq", "bun"]) {
      const log = tool === "bun" ? `printf 'bun %s\\n' "$*" >>"$FAKE_LOG"\n` : "";
      executable(join(dir, "bin", tool), `#!/bin/sh\n${log}`);
    }

    const proc = Bun.spawnSync(["bash", join(dir, "scripts/verify-go.sh")], {
      env: baseEnv(dir),
      stdout: "pipe",
      stderr: "pipe",
    });
    expect(proc.exitCode, proc.stderr.toString()).toBe(0);

    const calls = readFileSync(join(dir, "calls.log"), "utf8").trim().split("\n");
    expect(calls.at(-1)).toBe("govulncheck ./...");
    expect(calls).toContain("bun test scripts/vulncheck.test.ts");
    expect(calls.filter((call) => call.startsWith("go run"))).toEqual([]);
  });
});
