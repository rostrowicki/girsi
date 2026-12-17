// Command girsi is a Twitch-focused IRC client. This is the headless M0-M2 build:
// it connects, joins channels and prints chat to stdout.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"log"
	"os"
	"os/signal"
	"strings"
	"time"

	"girsi/internal/conn"
	"girsi/internal/irc"
)

type listFlag []string

func (l *listFlag) String() string     { return strings.Join(*l, ",") }
func (l *listFlag) Set(v string) error { *l = append(*l, normChannel(v)); return nil }

func normChannel(c string) string {
	c = strings.ToLower(strings.TrimSpace(c))
	if !strings.HasPrefix(c, "#") {
		c = "#" + c
	}
	return c
}

func main() {
	var channels listFlag
	nick := flag.String("nick", os.Getenv("GIRSI_NICK"), "Twitch login name (or GIRSI_NICK)")
	addr := flag.String("addr", "irc.chat.twitch.tv:6697", "server address")
	noTLS := flag.Bool("no-tls", false, "disable TLS")
	flag.Var(&channels, "join", "channel to join (repeatable)")
	flag.Parse()

	token := os.Getenv("GIRSI_TOKEN") // env only, so it does not show up in process listings
	if *nick == "" || token == "" {
		log.Fatal("nick (-nick/GIRSI_NICK) and token (GIRSI_TOKEN) are required")
	}
	if !strings.HasPrefix(token, "oauth:") {
		token = "oauth:" + token
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()

	c := conn.New(conn.Config{
		Addr: *addr, TLS: !*noTLS, Nick: strings.ToLower(*nick), Pass: token,
		Caps:     []string{"twitch.tv/tags", "twitch.tv/commands", "twitch.tv/membership"},
		Channels: channels,
		Logf:     func(f string, a ...any) { log.Printf(f, a...) },
	})
	err := c.Run(ctx, printMessage)
	if err != nil && !errors.Is(err, context.Canceled) {
		log.Fatal(err)
	}
}

func printMessage(m *irc.Message) {
	ts := time.Now().Format("15:04:05")
	switch m.Command {
	case "PRIVMSG":
		name := m.Tags["display-name"]
		if name == "" {
			name = m.Nick()
		}
		fmt.Printf("%s %s <%s> %s\n", ts, m.Params[0], name, m.Trailing())
	case "NOTICE", "USERNOTICE", "CLEARCHAT", "CLEARMSG", "ROOMSTATE", "RECONNECT":
		fmt.Printf("%s -!- %s %s\n", ts, m.Command, strings.Join(m.Params, " "))
	}
}
