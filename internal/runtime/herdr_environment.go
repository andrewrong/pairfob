package runtime

import (
	"os"
	"strings"
)

// herdrEnvironment is the environment for a Herdr child. Pairfob treats an
// empty connection variable as unset, but Herdr takes it as an address and
// fails to connect, so those are dropped. Set values pass through unchanged.
func herdrEnvironment() []string {
	environment := make([]string, 0, len(os.Environ()))
	for _, entry := range os.Environ() {
		key, value, _ := strings.Cut(entry, "=")
		if value == "" && (key == "HERDR_SOCKET_PATH" || key == "HERDR_CLIENT_SOCKET_PATH" || key == "XDG_CONFIG_HOME") {
			continue
		}
		environment = append(environment, entry)
	}
	return environment
}
