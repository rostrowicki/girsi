package main

import (
	"bufio"
	"errors"
	"fmt"
	"os"
	"strings"

	"golang.org/x/term"

	"github.com/rostrowicki/girsi/internal/config"
)

const configUsage = `usage:
  girsi config                    show the configuration (tokens are never printed)
  girsi config set <key> <value>  e.g. twitch.nick mylogin, twitch.channels "#a,#b", log_dir C:/logs
  girsi config token [chatnet]    read the OAuth token from a hidden prompt (or stdin) and save it
  girsi config setup              ask for nick, token and channels`

// runConfig implements "girsi config": view and edit the config file without starting the client.
func runConfig(cfg *config.Config, args []string) error {
	if len(args) == 0 {
		fmt.Println("config file:", cfg.Path)
		for _, l := range cfg.Describe() {
			fmt.Println(" ", l)
		}
		return nil
	}
	switch args[0] {
	case "set":
		if len(args) < 3 {
			return errors.New(configUsage)
		}
		if err := cfg.Set(args[1], strings.Join(args[2:], " ")); err != nil {
			return err
		}
		fmt.Println(args[1], "saved")
		return cfg.Save()
	case "token":
		net := "twitch"
		if len(args) > 1 {
			net = args[1]
		}
		tok, err := promptSecret("OAuth token for " + net + ": ")
		if err != nil {
			return err
		}
		if err := cfg.Set(net+".token", tok); err != nil {
			return err
		}
		fmt.Println(net + ".token saved")
		return cfg.Save()
	case "setup":
		return runSetup(cfg)
	}
	return errors.New(configUsage)
}

func runSetup(cfg *config.Config) error {
	if !term.IsTerminal(int(os.Stdin.Fd())) {
		return errors.New("setup needs an interactive terminal; use `girsi config set` and `girsi config token` instead")
	}
	in := bufio.NewReader(os.Stdin)
	for _, name := range cfg.Names() {
		n := cfg.Chatnets[name]
		nick, err := prompt(in, fmt.Sprintf("[%s] Twitch login", name), n.Nick)
		if err != nil {
			return err
		}
		if err := cfg.Set(name+".nick", nick); err != nil {
			return err
		}
		chans, err := prompt(in, fmt.Sprintf("[%s] channels to join (comma separated)", name), strings.Join(n.Channels, ","))
		if err != nil {
			return err
		}
		if err := cfg.Set(name+".channels", chans); err != nil {
			return err
		}
		tok, err := promptSecret(fmt.Sprintf("[%s] OAuth token (empty keeps the current one): ", name))
		if err != nil {
			return err
		}
		if tok != "" {
			if err := cfg.Set(name+".token", tok); err != nil {
				return err
			}
		}
	}
	if err := cfg.Save(); err != nil {
		return err
	}
	fmt.Println("saved", cfg.Path)
	return nil
}

func prompt(in *bufio.Reader, label, def string) (string, error) {
	if def != "" {
		fmt.Printf("%s [%s]: ", label, def)
	} else {
		fmt.Printf("%s: ", label)
	}
	s, err := in.ReadString('\n')
	if err != nil && s == "" {
		return "", err
	}
	if s = strings.TrimSpace(s); s == "" {
		return def, nil
	}
	return s, nil
}

// promptSecret reads a line without echo when stdin is a terminal.
func promptSecret(label string) (string, error) {
	fmt.Fprint(os.Stderr, label)
	defer fmt.Fprintln(os.Stderr)
	if fd := int(os.Stdin.Fd()); term.IsTerminal(fd) {
		b, err := term.ReadPassword(fd)
		return strings.TrimSpace(string(b)), err
	}
	s, err := bufio.NewReader(os.Stdin).ReadString('\n')
	if err != nil && s == "" {
		return "", err
	}
	return strings.TrimSpace(s), nil
}
