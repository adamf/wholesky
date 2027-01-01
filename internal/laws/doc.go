package laws

import (
	"fmt"
	"strings"
)

// Doc is a machine as docs/laws.md has it: the table of its moves, and a
// diagram of its states. The docs are held against it (docs_test.go): a
// part of the docs that is not the machine's fails the test.
func Doc(m *Machine) string {
	var b strings.Builder
	fmt.Fprintf(&b, "Class: %s. Machine: %s. A new thing is %s.\n\n", m.Class, m.Name, m.Start)
	b.WriteString("| From | Event | To | Needs | Source |\n| --- | --- | --- | --- | --- |\n")
	for _, mv := range m.Moves {
		needs := "None"
		if len(mv.Needs) > 0 {
			needs = strings.Join(mv.Needs, ". ")
		}
		fmt.Fprintf(&b, "| %s | %s | %s | %s | %s |\n", mv.From, mv.On, mv.To, needs, mv.Source)
	}
	b.WriteString("\n```mermaid\nstateDiagram-v2\n")
	id := map[State]string{}
	for i, s := range m.States() {
		id[s] = fmt.Sprintf("s%d", i)
		fmt.Fprintf(&b, "    state \"%s\" as s%d\n", s, i)
	}
	fmt.Fprintf(&b, "    [*] --> %s\n", id[m.Start])
	for _, mv := range m.Moves {
		fmt.Fprintf(&b, "    %s --> %s: %s\n", id[mv.From], id[mv.To], mv.On)
	}
	for _, s := range m.Ends() {
		fmt.Fprintf(&b, "    %s --> [*]\n", id[s])
	}
	b.WriteString("```\n")
	return b.String()
}

// DocMark is the line of docs/laws.md that begins the part of a machine,
// and DocEnd the line that ends it. The text between the 2 is Doc.
func DocMark(m *Machine) string { return fmt.Sprintf("<!-- machine: %s / %s -->", m.Class, m.Name) }

// DocEnd ends the part of a machine in docs/laws.md.
const DocEnd = "<!-- end of the machine -->"
