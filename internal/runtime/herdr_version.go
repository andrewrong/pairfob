package runtime

import (
	"context"
	"os/exec"
	"regexp"
	"strings"
)

var herdrVersionLine = regexp.MustCompile(`^herdr (\d+\.\d+\.\d+)$`)

// TerminalProgramVersion asks the program that opens terminals for its version.
// It answers "unknown" for anything but a plain version line, so nothing else
// the program prints can reach a log.
func (h *Herdr) TerminalProgramVersion(ctx context.Context) string {
	const unknown = "unknown"
	binary, err := h.resolveBinary()
	if err != nil {
		return unknown
	}
	out := &boundedText{remaining: 256}
	cmd := exec.CommandContext(ctx, binary, "--version")
	cmd.Stdout = out
	cmd.WaitDelay = herdrTerminalIOWait
	if err := cmd.Run(); err != nil {
		return unknown
	}
	match := herdrVersionLine.FindStringSubmatch(strings.TrimSpace(out.String()))
	if match == nil {
		return unknown
	}
	return match[1]
}
