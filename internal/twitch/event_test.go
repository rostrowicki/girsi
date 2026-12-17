package twitch

import (
	"reflect"
	"testing"
	"time"

	"github.com/rostrowicki/girsi/internal/irc"
)

func decode(t *testing.T, line string) Event {
	t.Helper()
	m, err := irc.Parse(line)
	if err != nil {
		t.Fatal(err)
	}
	return Decode(m)
}

func TestDecodeChat(t *testing.T) {
	ev := decode(t, `@badges=broadcaster/1,subscriber/12;bits=100;color=#1E90FF;display-name=Streamer;emotes=25:0-4,12-16/1902:6-10;id=abc;tmi-sent-ts=1700000000123 :streamer!streamer@streamer.tmi.twitch.tv PRIVMSG #streamer :Kappa Keepo Kappa hi`)
	c, ok := ev.(Chat)
	if !ok {
		t.Fatalf("got %T", ev)
	}
	if c.DisplayName != "Streamer" || c.Channel != "#streamer" || c.Bits != 100 || c.Color != "#1E90FF" || c.ID != "abc" {
		t.Fatalf("%+v", c)
	}
	if !reflect.DeepEqual(c.Badges, []Badge{{"broadcaster", "1"}, {"subscriber", "12"}}) {
		t.Fatalf("%+v", c.Badges)
	}
	if !reflect.DeepEqual(c.Emotes, []Emote{{"25", 0, 4}, {"1902", 6, 10}, {"25", 12, 16}}) {
		t.Fatalf("%+v", c.Emotes)
	}
	if !c.Time.Equal(time.UnixMilli(1700000000123)) {
		t.Fatal(c.Time)
	}
	if got := Format(c); got != "#streamer <~+Streamer> Kappa Keepo Kappa hi [100 bits]" {
		t.Fatal(got)
	}
}

func TestDecodeActionAndFallbackName(t *testing.T) {
	c := decode(t, ":bob!bob@bob.tmi.twitch.tv PRIVMSG #c :\x01ACTION waves\x01").(Chat)
	if !c.Action || c.Text != "waves" || c.DisplayName != "bob" {
		t.Fatalf("%+v", c)
	}
	if got := Format(c); got != "#c * bob waves" {
		t.Fatal(got)
	}
}

func TestDecodeModerationAndNotices(t *testing.T) {
	if cc := decode(t, `@ban-duration=600 :tmi.twitch.tv CLEARCHAT #c :troll`).(ClearChat); cc.Target != "troll" || cc.Duration != 10*time.Minute {
		t.Fatalf("%+v", cc)
	}
	if cc := decode(t, `:tmi.twitch.tv CLEARCHAT #c`).(ClearChat); cc.Target != "" {
		t.Fatalf("%+v", cc)
	}
	if got := Format(decode(t, `:tmi.twitch.tv CLEARCHAT #c :troll`)); got != "#c -!- troll was banned" {
		t.Fatal(got)
	}
	cm := decode(t, `@login=troll;target-msg-id=x :tmi.twitch.tv CLEARMSG #c :bad words`).(ClearMsg)
	if cm.Login != "troll" || cm.TargetMsgID != "x" || cm.Text != "bad words" {
		t.Fatalf("%+v", cm)
	}
	un := decode(t, `@msg-id=resub;system-msg=Bob\ssubscribed\sfor\s3\smonths. :tmi.twitch.tv USERNOTICE #c :great stream`).(UserNotice)
	if un.SystemMsg != "Bob subscribed for 3 months." || un.Text != "great stream" {
		t.Fatalf("%+v", un)
	}
	if n := decode(t, `@msg-id=msg_banned :tmi.twitch.tv NOTICE #c :You are banned`).(Notice); n.MsgID != "msg_banned" {
		t.Fatalf("%+v", n)
	}
}

func TestDecodeStateAndIgnored(t *testing.T) {
	rs := decode(t, `@slow=30;emote-only=0 :tmi.twitch.tv ROOMSTATE #c`).(RoomState)
	if rs.Tags["slow"] != "30" {
		t.Fatalf("%+v", rs)
	}
	if _, ok := decode(t, `:tmi.twitch.tv RECONNECT`).(Reconnect); !ok {
		t.Fatal("reconnect")
	}
	if decode(t, `:tmi.twitch.tv 001 me :Welcome`) != nil || decode(t, `:a!a@a JOIN #c`) != nil {
		t.Fatal("expected nil")
	}
}

func TestParseEmotesMalformed(t *testing.T) {
	if got := ParseEmotes("25:x-y,3-1,2-4/bad"); !reflect.DeepEqual(got, []Emote{{"25", 2, 4}}) {
		t.Fatalf("%+v", got)
	}
}
