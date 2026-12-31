package runtime

// TerminalOpenStage says how far a terminal open got before it failed.
type TerminalOpenStage string

// Stages of opening a terminal that the runtime itself goes through.
const (
	StageSpawn      TerminalOpenStage = "spawn"
	StageFirstFrame TerminalOpenStage = "first_frame"
)

// TerminalOpenReason is a closed set of causes. It never carries text from
// Herdr, so it is safe to log and trace.
type TerminalOpenReason string

// The reasons a terminal open can fail.
const (
	ReasonBinaryMissing    TerminalOpenReason = "binary_missing"
	ReasonNotExecutable    TerminalOpenReason = "not_executable"
	ReasonSpawn            TerminalOpenReason = "spawn"
	ReasonTimeout          TerminalOpenReason = "timeout"
	ReasonServerConnection TerminalOpenReason = "server_connection"
	ReasonPaneMissing      TerminalOpenReason = "pane_missing"
	ReasonAlreadyAttached  TerminalOpenReason = "already_attached"
	ReasonBadRecord        TerminalOpenReason = "bad_record"
	ReasonClosedRecord     TerminalOpenReason = "closed_record"
	ReasonExited           TerminalOpenReason = "exited"
	ReasonOther            TerminalOpenReason = "other"
)

// TerminalOpenError describes a failed open. Its message and the Fault it wraps
// are those of the underlying error, so callers answer the phone unchanged.
type TerminalOpenError struct {
	Stage  TerminalOpenStage
	Reason TerminalOpenReason
	// ExitCode is meaningful only when Exited is true.
	ExitCode int
	Exited   bool
	Err      error
}

func (e *TerminalOpenError) Error() string { return e.Err.Error() }

func (e *TerminalOpenError) Unwrap() error { return e.Err }
