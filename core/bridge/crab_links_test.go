package bridge

import (
	"context"
	"slices"
	"testing"
	"time"

	"github.com/google/uuid"
)

func TestLinks(t *testing.T) {
	dir := t.TempDir()
	setOption(t, "name_prefix", "_")
	id := uuid.New()
	if err := javaGuard.load(dir); err != nil {
		t.Fatal(err)
	}
	javaGuard.data.Accounts[id.String()] = &guardAccount{Name: "Crab", UUID: id.String(), Last: time.Now()}
	long := uuid.New()
	javaGuard.data.Accounts[long.String()] = &guardAccount{Name: "SixteenLettersOK", UUID: long.String(), Last: time.Now()}
	if got, _ := javaGuard.account(bedrockName(JavaPlayer{Name: "SixteenLettersOK", UUID: long})); got != long.String() {
		t.Errorf("a name that was cut: %q", got)
	}
	javaGuard.data.Accounts["old"] = &guardAccount{Name: "crab", UUID: "old", Last: time.Now().Add(-time.Hour)}
	b := &javaLinks
	if err := b.load(dir); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { b.links, b.online, b.wanted = nil, nil, nil })
	const xuid, client = "2535400000000001", "bbf10b32-9005-4de5-80fb-41d477de0b83"
	who := JavaPlayer{Name: "Crab", UUID: id}
	provider := OnlineIdentity{Secret: "s"}
	in := func() (*BedrockLogin, error) { return provider.BedrockLogin(context.Background(), who) }

	own, err := in()
	if err != nil || own.IdentityData.DisplayName != "_Crab" {
		t.Fatal(own, err)
	}
	for _, bad := range []linkOrder{
		{Action: "link", Java: "_Nobody", Bedrock: "Crab Man", XUID: xuid, ClientID: client},
		{Action: "link", Java: "_Crab", Bedrock: "Crab Man", ClientID: client},
		{Action: "link", Java: "_Crab", Bedrock: "Crab Man", XUID: xuid},
		{Action: "unlink", Name: "_Crab"},
	} {
		if _, err := b.do(bad); err == nil {
			t.Errorf("went through: %+v", bad)
		}
	}
	if _, err := b.do(linkOrder{Action: "link", Java: "_Crab", Bedrock: "Crab Man", XUID: xuid, ClientID: client}); err != nil {
		t.Fatal(err)
	}
	if _, err := b.do(linkOrder{Action: "link", Java: "_crab", Bedrock: "Other", XUID: "2535400000000002", ClientID: client}); err == nil {
		t.Error("a Java account linked twice")
	}
	l, err := in()
	if err != nil {
		t.Fatal(err)
	}
	if d := l.IdentityData; d.DisplayName != "Crab Man" || d.XUID != xuid || d.Identity != client || l.selfSignedID != client || l.trustSecret != "s" {
		t.Errorf("the linked login: %+v", l)
	}
	if err := BedrockSeen(xuid, "New Name", client, true); err != nil {
		t.Fatal(err)
	}
	if b.leftBedrock(xuid, 60*time.Millisecond) {
		t.Error("on twice")
	}
	if got := BedrockLeave(); len(got) != 0 {
		t.Errorf("still sent away after the login gave up: %v", got)
	}
	sent := make(chan bool)
	go func() {
		defer close(sent)
		for end := time.Now().Add(5 * time.Second); time.Now().Before(end); time.Sleep(5 * time.Millisecond) {
			if slices.Equal(BedrockLeave(), []string{xuid}) {
				_ = BedrockSeen(xuid, "New Name", client, false)
				return
			}
		}
		t.Error("nobody was asked to leave")
	}()
	if l, err := in(); err != nil || l.IdentityData.DisplayName != "New Name" {
		t.Errorf("the switch to Java: %+v %v", l, err)
	}
	<-sent
	if got := BedrockLeave(); len(got) != 0 {
		t.Errorf("sent away after the switch: %v", got)
	}
	c := &linkBook{}
	if err := c.load(dir); err != nil || len(c.links) != 1 || c.links[0].Bedrock != "New Name" {
		t.Errorf("read back: %v %+v", err, c.links)
	}
	for _, name := range []string{"_Crab", "new name"} {
		if _, ok := b.ofName(name); !ok {
			t.Errorf("not found by %q", name)
		}
	}
	if _, ok := b.ofName("Crab"); ok {
		t.Error("a Bedrock player named like the Java account is taken for it")
	}
	if _, err := b.do(linkOrder{Action: "unlink", Name: "New Name"}); err != nil {
		t.Fatal(err)
	}
	if back, err := in(); err != nil || back.IdentityData != own.IdentityData {
		t.Errorf("after the link: %+v %v", back, err)
	}
}
