// Command girsi is a Twitch-focused IRC client. This is the line-mode build: it loads the
// config, connects, prints chat and reads commands from stdin (the TUI comes in M5).
package main

import (
	"bufio"
	"context"
	"errors"
	"flag"
	"fmt"
	"log"
	"os"
	"os/signal"
	"strconv"
	"strings"

	"github.com/rostrowicki/girsi/internal/chatlog"
	"github.com/rostrowicki/girsi/internal/config"
	"github.com/rostrowicki/girsi/internal/core"
	"github.com/rostrowicki/girsi/internal/tui"
	"github.com/rostrowicki/girsi/internal/web"
)

// version is set at build time: -ldflags "-X main.version=1.2.3".
var version = "dev"

type listFlag []string

func (l *listFlag) String() string     { return strings.Join(*l, ",") }
func (l *listFlag) Set(v string) error { *l = append(*l, config.NormalizeChannel(v)); return nil }

func main() {
	var channels listFlag
	cfgPath := flag.String("config", "", "config file (default: user config dir, girsi/config.toml)")
	nick := flag.String("nick", "", "quick start: Twitch login name; defines chatnet \"twitch\" (token from GIRSI_TOKEN)")
	flag.Var(&channels, "join", "quick start: channel to join (repeatable)")
	plain := flag.Bool("plain", false, "line mode instead of the full-screen TUI (for pipes and logging)")
	listen := flag.String("listen", "127.0.0.1:0", "ui: loopback address for the web server")
	showVersion := flag.Bool("version", false, "print version and exit")
	args := os.Args[1:]
	sub := ""
	if len(args) > 0 && (args[0] == "ui" || args[0] == "config" || args[0] == "auth") {
		sub, args = args[0], args[1:]
	}
	uiMode := sub == "ui"
	flag.CommandLine.Parse(args)
	if sub == "" && flag.NArg() > 0 && (flag.Arg(0) == "ui" || flag.Arg(0) == "config" || flag.Arg(0) == "auth") {
		// global flags given before the subcommand: girsi -config path config set ...
		sub = flag.Arg(0)
		uiMode = sub == "ui"
		flag.CommandLine.Parse(flag.Args()[1:])
	}
	if *showVersion {
		fmt.Println("girsi", version)
		return
	}

	if *cfgPath == "" {
		p, err := config.DefaultPath()
		if err != nil {
			log.Fatal(err)
		}
		*cfgPath = p
	}
	if created, err := config.EnsureFile(*cfgPath); err != nil {
		log.Fatal(err)
	} else if created {
		fmt.Fprintf(os.Stderr, "created default config %s (set nick and token with /set and /token, `girsi config`, or the web UI)\n", *cfgPath)
	}
	cfg, err := config.Load(*cfgPath)
	if err != nil {
		log.Fatal(err)
	}
	if sub == "auth" {
		if err := runAuth(cfg, flag.Args()); err != nil {
			log.Fatal(err)
		}
		return
	}
	if sub == "config" {
		if err := runConfig(cfg, flag.Args()); err != nil {
			log.Fatal(err)
		}
		return
	}
	if *nick != "" {
		if cfg.Chatnets == nil {
			cfg.Chatnets = map[string]config.Chatnet{}
		}
		cfg.Chatnets["twitch"] = config.Chatnet{
			Nick: strings.ToLower(*nick), Address: config.DefaultAddress, TokenEnv: config.DefaultTokenEnv,
			Autoconnect: true, Channels: channels,
		}
	}
	if len(cfg.Chatnets) == 0 {
		log.Fatalf("no chatnets configured in %s; use -nick/-join or create the config file", *cfgPath)
	}

	opts := core.Options{}
	if cfg.LogDir != "" {
		lg := chatlog.New(cfg.LogDir)
		defer lg.Close()
		opts.Logger = lg
	}
	c := core.New(cfg, opts)

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	if uiMode {
		if err := runUI(ctx, stop, c, *listen); err != nil {
			log.Fatal(err)
		}
		return
	}
	if !*plain {
		c.Start(ctx)
		defer c.Close()
		if err := tui.Run(ctx, c); err != nil {
			log.Fatal(err)
		}
		return
	}
	runPlain(ctx, c)
}

func runUI(ctx context.Context, stop context.CancelFunc, c *core.Core, listen string) error {
	srv, err := web.New(c, stop)
	if err != nil {
		return err
	}
	c.Start(ctx)
	defer c.Close()
	return srv.ListenAndServe(ctx, listen, func(u string) {
		fmt.Println("girsi web UI (Ctrl+C to stop):")
		fmt.Println("  " + u)
	})
}

func runPlain(ctx context.Context, c *core.Core) {
	events, cancel := c.Subscribe()
	defer cancel()
	c.Start(ctx)
	defer c.Close()

	current := firstWindow(c)
	go func() {
		for ev := range events {
			if ev.Kind == core.EvLine {
				fmt.Printf("%s [%s/%s] %s\n", ev.Line.Time.Format("15:04:05"), ev.Window.Net, ev.Window.Name, ev.Line.Plain())
			}
		}
	}()

	lines := make(chan string)
	go func() {
		in := bufio.NewScanner(os.Stdin)
		for in.Scan() {
			lines <- in.Text()
		}
		close(lines)
	}()
	for {
		select {
		case <-ctx.Done():
			return
		case l, ok := <-lines:
			if !ok {
				<-ctx.Done()
				return
			}
			if next, handled := switchWindow(c, l); handled {
				if next != (core.WindowID{}) {
					current = next
					c.MarkRead(current)
					fmt.Printf("-- window: %s/%s\n", current.Net, current.Name)
				}
				continue
			}
			if err := c.Exec(ctx, current, l); errors.Is(err, core.ErrQuit) {
				return
			} else if target, ok := core.JoinTarget(current, l); ok && err == nil {
				current = target
				c.MarkRead(current)
				fmt.Printf("-- window: %s/%s\n", current.Net, current.Name)
			}
		}
	}
}

func firstWindow(c *core.Core) core.WindowID {
	ws := c.Windows()
	for _, w := range ws {
		if w.ID.IsChannel() {
			return w.ID
		}
	}
	return ws[0].ID
}

// switchWindow handles "/win", "/win N" and "/win #channel"; bare "/win" lists the windows.
func switchWindow(c *core.Core, input string) (next core.WindowID, handled bool) {
	cmd, arg, _ := strings.Cut(strings.TrimSpace(input), " ")
	if cmd != "/win" && cmd != "/window" {
		return core.WindowID{}, false
	}
	ws := c.Windows()
	arg = strings.TrimSpace(arg)
	if arg == "" {
		for i, w := range ws {
			fmt.Printf("  %d. %s/%s (unread %d, highlights %d)\n", i+1, w.ID.Net, w.ID.Name, w.Unread, w.Highlights)
		}
		return core.WindowID{}, true
	}
	if n, err := strconv.Atoi(arg); err == nil && n >= 1 && n <= len(ws) {
		return ws[n-1].ID, true
	}
	for _, w := range ws {
		if strings.EqualFold(w.ID.Name, arg) || strings.EqualFold(w.ID.Name, "#"+arg) {
			return w.ID, true
		}
	}
	fmt.Println("-- no such window")
	return core.WindowID{}, true
}
