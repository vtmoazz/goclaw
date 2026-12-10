package personal

import (
	"reflect"
	"testing"

	"github.com/nextlevelbuilder/goclaw/internal/channels/zalo/personal/protocol"
)

func TestBuildMentions(t *testing.T) {
	members := map[string][]string{
		"1000000000000000001": {"Tom"},
		"1000000000000000002": {"Minh Châu"},
		"1000000000000000003": {"Hoa Mai"},
	}
	const self = "1000000000000000003"

	tests := []struct {
		name string
		text string
		want []protocol.TMention
	}{
		{
			name: "leading tag",
			text: "@Tom\nWeb đã sửa xong.",
			want: []protocol.TMention{{UID: "1000000000000000001", Pos: 0, Len: 4}},
		},
		{
			name: "position counts UTF-16 units after accented text and emoji",
			text: "Xong rồi 🎉 @Minh Châu ơi",
			// "Xong rồi " is 9 units, the emoji is 2, then a space.
			want: []protocol.TMention{{UID: "1000000000000000002", Pos: 12, Len: 10}},
		},
		{
			name: "case insensitive and several tags",
			text: "@tom và @Minh Châu",
			want: []protocol.TMention{
				{UID: "1000000000000000001", Pos: 0, Len: 4},
				{UID: "1000000000000000002", Pos: 8, Len: 10},
			},
		},
		{
			name: "name followed by a letter is not a tag",
			text: "@Tommy chào",
			want: nil,
		},
		{
			name: "punctuation after the name still tags",
			text: "@Tom, xong rồi",
			want: []protocol.TMention{{UID: "1000000000000000001", Pos: 0, Len: 4}},
		},
		{
			name: "the bot never tags itself",
			text: "@Hoa Mai đây",
			want: nil,
		},
		{
			name: "unknown name and bare at sign",
			text: "gửi @ai đó, email a@b",
			want: nil,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := buildMentions(tt.text, members, self)
			if !reflect.DeepEqual(got, tt.want) {
				t.Fatalf("buildMentions(%q) = %+v, want %+v", tt.text, got, tt.want)
			}
		})
	}
}

func TestBuildMentionsPrefersLongestName(t *testing.T) {
	members := map[string][]string{
		"1": {"Tom"},
		"2": {"Tom Nguyễn"},
	}
	got := buildMentions("@Tom Nguyễn ơi", members, "")
	want := []protocol.TMention{{UID: "2", Pos: 0, Len: 11}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %+v, want %+v", got, want)
	}
}

func TestBuildMentionsNoMembers(t *testing.T) {
	if got := buildMentions("@Tom", nil, ""); got != nil {
		t.Fatalf("got %+v, want nil", got)
	}
}

func TestRememberGroupMemberFeedsMentions(t *testing.T) {
	c := &Channel{}
	c.rememberGroupMember("g1", "1000000000000000001", "Tom")
	c.rememberGroupMember("g1", "1000000000000000001", "Tom")
	gm := c.groupMemberCache("g1")
	if names := gm.names["1000000000000000001"]; !reflect.DeepEqual(names, []string{"Tom"}) {
		t.Fatalf("names = %v, want [Tom]", names)
	}
	got := buildMentions("@Tom", gm.names, "")
	if len(got) != 1 || got[0].UID != "1000000000000000001" {
		t.Fatalf("got %+v", got)
	}
}

func TestRewriteUIDMentions(t *testing.T) {
	members := map[string][]string{"1000000000000000002": {"Minh Châu"}}
	tests := map[string]string{
		"@1000000000000000002 ngủ ngon": "@Minh Châu ngủ ngon",
		"@999 không phải thành viên":    "@999 không phải thành viên",
		"email a@b và @ trống":          "email a@b và @ trống",
		"không có tag":                  "không có tag",
	}
	for in, want := range tests {
		got := rewriteUIDMentions(in, members)
		if got != want {
			t.Errorf("rewriteUIDMentions(%q) = %q, want %q", in, got, want)
		}
		if in == "@1000000000000000002 ngủ ngon" {
			if m := buildMentions(got, members, ""); len(m) != 1 || m[0].Len != 10 {
				t.Errorf("mentions after rewrite = %+v", m)
			}
		}
	}
}

func TestIsAllowlistedGroup(t *testing.T) {
	c := &Channel{}
	c.config.GroupAllowFrom = []string{"2000000000000000001"}
	if !c.isAllowlistedGroup("2000000000000000001") {
		t.Fatal("listed group not recognised")
	}
	if c.isAllowlistedGroup("1000000000000000001") {
		t.Fatal("user ID treated as group")
	}
}
