package airline

import (
	"bytes"
	"testing"
)

// A text of a CSV file that begins with =, +, - or @ is a formula to a
// spreadsheet. A holder gives its own name, and the name is a cell of
// the audit. The file has such a text with an apostrophe before it. A
// number below 0 is a number, and the JSON lines have the text as given.
func TestACSVCellIsNotAFormula(t *testing.T) {
	tab := &Table{Name: "audit", Columns: []string{"holder", "delay", "note"},
		Rows: [][]any{
			{`=HYPERLINK("http://a.example","x")`, -5, "+1"},
			{"@SUM(A1)", int64(-7), "-2+3"},
			{"Edith", -1.5, "a - b = c"},
			{"\tx", 0, "\rx"},
		}}
	var csv, lines bytes.Buffer
	if err := tab.WriteCSV(&csv); err != nil {
		t.Fatal(err)
	}
	want := "holder,delay,note\n" +
		`"'=HYPERLINK(""http://a.example"",""x"")",-5,'+1` + "\n" +
		"'@SUM(A1),-7,'-2+3\n" +
		"Edith,-1.5,a - b = c\n" +
		"'\tx,0,\"'\rx\"\n"
	if csv.String() != want {
		t.Errorf("the CSV is\n%q\nwant\n%q", csv.String(), want)
	}
	if err := tab.WriteJSONL(&lines); err != nil {
		t.Fatal(err)
	}
	if !bytes.Contains(lines.Bytes(), []byte(`"holder":"@SUM(A1)"`)) || bytes.Contains(lines.Bytes(), []byte(`'@SUM`)) {
		t.Errorf("the JSON lines changed a text: %s", lines.String())
	}
}
