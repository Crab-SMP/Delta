package service

// The widths of Java's own letters in pixels, without bold (font/include/default.json of 26.4). Anything else is 6.
var listWidths = map[rune]int{}

func init() {
	for w, s := range map[int]string{
		2: "!',.:;i|·",
		3: "`l•",
		4: " \"()*I[]t{}ɪ",
		5: "<>fk●",
		7: "@~–»«",
		8: "★",
		9: "—",
	} {
		for _, r := range s {
			listWidths[r] = w
		}
	}
}
