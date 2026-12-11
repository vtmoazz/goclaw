package protocol

import (
	"reflect"
	"testing"
)

func TestMemberUIDs(t *testing.T) {
	got := memberUIDs(groupInfo{MemVerList: []string{"1000000000000000001_0", "1000000000000000002_3"}})
	want := []string{"1000000000000000001", "1000000000000000002"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("memVerList: got %v, want %v", got, want)
	}
	got = memberUIDs(groupInfo{MemberIDs: []string{"1000000000000000003"}})
	if !reflect.DeepEqual(got, []string{"1000000000000000003"}) {
		t.Fatalf("memberIds fallback: got %v", got)
	}
	if got := memberUIDs(groupInfo{}); len(got) != 0 {
		t.Fatalf("empty: got %v", got)
	}
}

func TestParseMemberProfiles(t *testing.T) {
	plain := []byte(`{"profiles":{
		"1000000000000000001_0":{"id":"1000000000000000001","displayName":"Tom","zaloName":"Tom"},
		"1000000000000000002":{"displayName":"Minh Châu","zaloName":"Minh Châu"}
	},"unchangeds_profile":[]}`)
	got, err := parseMemberProfiles(plain)
	if err != nil {
		t.Fatal(err)
	}
	want := []GroupMember{
		{UserID: "1000000000000000001", DisplayName: "Tom", ZaloName: "Tom"},
		{UserID: "1000000000000000002", DisplayName: "Minh Châu", ZaloName: "Minh Châu"},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %+v, want %+v", got, want)
	}
}

func TestMissingMemberUIDs(t *testing.T) {
	info := groupInfo{
		CurrentMems: []GroupMember{{UserID: "1"}, {UserID: "2"}},
		MemVerList:  []string{"1_0", "2_3", "3_0", "4_1"},
		MemberIDs:   []string{"4", "5"},
	}
	got := missingMemberUIDs(info)
	want := []string{"3", "4", "5"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("missingMemberUIDs = %v, want %v", got, want)
	}
}
