package install

import (
	"path/filepath"

	"github.com/BurntSushi/toml"

	"agentdeck/internal/wire"
)

// inlineCodexHooks looks for permission hooks in config.toml, where Codex reads
// hooks as well. The file is only read. One that cannot be read is Codex's
// business and gives nothing here.
func (c *Change) inlineCodexHooks() []string {
	if c.Tool != wire.Codex {
		return nil
	}
	var config struct {
		Hooks struct {
			PermissionRequest []struct {
				Hooks []struct {
					Type    string `toml:"type"`
					Command string `toml:"command"`
					Tool    string `toml:"tool"`
				} `toml:"hooks"`
			}
		} `toml:"hooks"`
	}
	if _, err := toml.DecodeFile(filepath.Join(filepath.Dir(c.Path), "config.toml"), &config); err != nil {
		return nil
	}
	var names []string
	for _, group := range config.Hooks.PermissionRequest {
		for _, handler := range group.Hooks {
			program, _ := cutWord(handler.Command)
			names = append(names, handlerName(handler.Type, program, "", handler.Tool))
		}
	}
	return names
}
