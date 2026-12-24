package web

import (
	"strings"
	"testing"
)

func TestParseCSV(t *testing.T) {
	in := "Title,Author,ISBN13,My Rating,Date Read,Exclusive Shelf\n" +
		`Piranesi,Susanna Clarke,"=""9781526622433""",5,2025/03/04,read` + "\n,,,,,\n"
	got, bad, err := parseCSV(strings.NewReader(in))
	if err != nil || bad != 1 || len(got) != 1 {
		t.Fatal(got, bad, err)
	}
	b := got[0]
	if b.ISBN != "9781526622433" || b.Status != "finished" || b.FinishedOn != "2025-03-04" || b.Rating != 5 {
		t.Fatalf("%+v", b)
	}
}
