package cli

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
)

const defaultServer = "http://127.0.0.1:8080"

// config is what "dk config" keeps between runs.
type config struct {
	Server string `json:"server"`
}

// configFile gives the path of the config file.
func (a *app) configFile() (string, error) {
	if dir := a.Getenv("XDG_CONFIG_HOME"); dir != "" {
		return filepath.Join(dir, "docket", "config.json"), nil
	}
	if dir := a.Getenv("HOME"); dir != "" {
		return filepath.Join(dir, ".config", "docket", "config.json"), nil
	}
	return "", errors.New("there is no place for the config file, because HOME is not set")
}

// loadConfig gives an empty config when there is no file.
func (a *app) loadConfig() (config, error) {
	var c config
	file, err := a.configFile()
	if err != nil {
		return c, nil
	}
	b, err := os.ReadFile(file)
	if errors.Is(err, fs.ErrNotExist) {
		return c, nil
	}
	if err == nil {
		err = json.Unmarshal(b, &c)
	}
	if err != nil {
		return config{}, fmt.Errorf("cannot use the config file %s: %w\nTo write it again, use \"dk config server ADDRESS\"", file, err)
	}
	return c, nil
}

// findServer gives the address of the server and where it comes from. The --server flag
// is first, then DOCKET_URL, the config file and the default. A config file that dk cannot
// read is an error, because the default could be a different Docket.
func (a *app) findServer() (server, from string, err error) {
	if a.server != nil {
		return *a.server, "--server", nil
	}
	if s := a.Getenv("DOCKET_URL"); s != "" {
		return s, "DOCKET_URL", nil
	}
	c, err := a.loadConfig()
	if err != nil {
		return "", "", err
	}
	if c.Server != "" {
		return c.Server, "the config file", nil
	}
	return defaultServer, "the default", nil
}

func showConfig(a *app, args []string) error {
	if err := noArgs(args); err != nil {
		return err
	}
	server, from, err := a.findServer()
	if err != nil {
		return err
	}
	file, err := a.configFile()
	if err != nil {
		return err
	}
	out := struct {
		Server string `json:"server"`
		From   string `json:"from"`
		File   string `json:"file"`
	}{server, from, file}
	return a.print(out, func() {
		fmt.Fprintf(a.Stdout, "Server: %s (from %s)\nConfig file: %s\n", server, from, file)
	})
}

func configServer(a *app, args []string) error {
	if err := needs(args, 1, 1); err != nil {
		return err
	}
	api, err := newClient(args[0]) // checks the address and completes it
	if err != nil {
		return err
	}
	file, err := a.configFile()
	if err != nil {
		return err
	}
	c := config{Server: api.base}
	b, err := json.MarshalIndent(c, "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
		return err
	}
	if err := os.WriteFile(file, append(b, '\n'), 0o644); err != nil {
		return err
	}
	if s := a.Getenv("DOCKET_URL"); s != "" {
		fmt.Fprintf(a.Stderr, "dk: DOCKET_URL is set, so dk uses %s and not the address in the config file.\n", s)
	}
	return a.print(c, func() { fmt.Fprintf(a.Stdout, "Saved the server %s in %s\n", c.Server, file) })
}
