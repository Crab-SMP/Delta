package javapack

import "testing"

// A form laid out for a player starts a new screen in the helper: a kept one holds on to the
// rows the earlier form had and this one has not.
func TestPerlinRequestNewScreenPerForm(t *testing.T) {
	lib := &uiLib{}
	d := &DrawData{Title: "t", Buttons: []FormButtonIn{{Text: "a"}}}
	if lib.perlinRequest(d, 1)["fresh"] != true {
		t.Error("a form's request keeps the last form's screen")
	}
	d.seenAll = true
	if lib.perlinRequest(d, 1)["fresh"] != false {
		t.Error("the conversion's passes start a screen each")
	}
}
