package core

import (
	"reflect"
	"testing"

	"github.com/rostrowicki/girsi/internal/config"
)

func TestComplete(t *testing.T) {
	c := New(&config.Config{Chatnets: map[string]config.Chatnet{
		"twitch": {Nick: "me", Channels: []string{"#alpha", "#beta"}},
	}}, Options{})
	id := WindowID{"twitch", "#alpha"}
	c.addLine(id, Line{Kind: LineChat, Nick: "Zoe", Text: "hi"})
	c.addLine(id, Line{Kind: LineChat, Nick: "zack", Text: "hi"})
	c.addLine(id, Line{Kind: LineOwn, Nick: "zed", Text: "hi"})
	c.addLine(id, Line{Kind: LineChat, Nick: "Zoe", Text: "again"})

	cases := []struct {
		input     string
		wantStart int
		want      []string
	}{
		{"/jo", 0, []string{"/join"}},
		{"/s", 0, []string{"/say", "/set", "/shoutout", "/slow", "/stream", "/subscribers"}},
		{"/join #b", 6, []string{"#beta"}},
		{"/part ", 6, []string{"#alpha", "#beta"}},
		{"/connect tw", 9, []string{"twitch"}},
		{"/set twitch.na", 5, nil},
		{"/set twitch.ni", 5, []string{"twitch.nick"}},
		{"/token o", 7, nil},
		{"z", 0, []string{"Zoe: ", "zack: "}}, // most recent chatter first, own lines ignored
		{"hello @za", 6, []string{"@zack"}},   // mid-message: no ": " suffix
		{"see #al", 4, []string{"#alpha"}},
		{"hello z", 6, []string{"Zoe", "zack"}},
		{"hello ", 6, nil},
	}
	for _, tc := range cases {
		start, got := c.Complete(id, tc.input)
		if start != tc.wantStart || !reflect.DeepEqual(got, tc.want) {
			t.Errorf("Complete(%q) = %d %q, want %d %q", tc.input, start, got, tc.wantStart, tc.want)
		}
	}
}
