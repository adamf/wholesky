package laws

import (
	"fmt"
	"strings"
)

// Doc is a machine as the pages of the laws have it: its diagram, and the
// table of its moves. The docs are held against it (docs_test.go): a part
// of the docs that is not the machine's fails the test.
//
// The diagram is a file, docs/laws/ID.svg, with the ID of DocID. This
// package does not draw it. The test of the data writes the tables to
// docs/atlas/machines.json, and scripts/atlas.py draws each machine from
// that file, for the pages of the laws and for the plates of the atlas.
func Doc(m *Machine) string {
	var b strings.Builder
	fmt.Fprintf(&b, "Class: %s. Machine: %s. A new thing is %s.\n\n", m.Class, m.Name, m.Start)
	fmt.Fprintf(&b, "![%s](laws/%s.svg)\n\n", DocAlt(m), DocID(m))
	b.WriteString("| From | Event | To | By the command | Needs | Source |\n| --- | --- | --- | --- | --- | --- |\n")
	for _, mv := range m.Moves {
		needs, by := "None", "None"
		if len(mv.Needs) > 0 {
			needs = strings.Join(mv.Needs, ". ")
		}
		if mv.By != "" {
			by = mv.By
		}
		fmt.Fprintf(&b, "| %s | %s | %s | %s | %s | %s |\n", mv.From, mv.On, mv.To, by, needs, mv.Source)
	}
	return b.String()
}

// DocID names a machine in the name of the file of its diagram and in the
// data of the atlas: the name of the machine in small letters, with a
// hyphen for each space. The test of the data fails when 2 machines have 1
// ID.
func DocID(m *Machine) string {
	var b strings.Builder
	for _, r := range strings.ToLower(m.Name) {
		switch {
		case r >= 'a' && r <= 'z', r >= '0' && r <= '9':
			b.WriteRune(r)
		case r == '\'':
		default:
			if s := b.String(); s != "" && !strings.HasSuffix(s, "-") {
				b.WriteByte('-')
			}
		}
	}
	return strings.TrimSuffix(b.String(), "-")
}

// DocAlt says the diagram of a machine in words, for a reader who does not
// see the picture: the states, the state of a new thing, and the states
// that no move leaves.
func DocAlt(m *Machine) string {
	states := m.States()
	names := make([]string, len(states))
	for i, s := range states {
		names[i] = string(s)
	}
	var b strings.Builder
	fmt.Fprintf(&b, "The state machine of %s, as a diagram. Each of its %d states is a row: %s. Each of its %d moves is a mark from the row of the state before to the row of the state after. A new thing is %s.",
		m.Name, len(states), strings.Join(names, "; "), len(m.Moves), m.Start)
	if ends := m.Ends(); len(ends) > 0 {
		names = names[:0]
		for _, s := range ends {
			names = append(names, string(s))
		}
		fmt.Fprintf(&b, " No move leaves: %s.", strings.Join(names, "; "))
	}
	return b.String()
}

// DocMark is the line of docs/laws.md that begins the part of a machine,
// and DocEnd the line that ends it. The text between the 2 is Doc.
func DocMark(m *Machine) string { return fmt.Sprintf("<!-- machine: %s / %s -->", m.Class, m.Name) }

// DocEnd ends the part of a machine in docs/laws.md.
const DocEnd = "<!-- end of the machine -->"
