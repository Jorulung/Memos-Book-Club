package web

import (
	"bytes"
	"io"
	"mime/multipart"
	"net/http"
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

func TestImportUpload(t *testing.T) {
	e := newTestEnv(t)
	e.login(t)
	if resp := e.get(t, "/import"); resp.StatusCode != http.StatusOK {
		t.Fatal("import page:", resp.StatusCode)
	}

	// Over the 1 MB form limit, to check that uploads get the larger one.
	var body bytes.Buffer
	m := multipart.NewWriter(&body)
	f, err := m.CreateFormFile("file", "books.csv")
	if err != nil {
		t.Fatal(err)
	}
	io.WriteString(f, "Title,Author,Padding\nPiranesi,Susanna Clarke,"+strings.Repeat("x", 2<<20)+"\n")
	m.Close()
	req, err := http.NewRequest(http.MethodPost, e.url("/import"), &body)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", m.FormDataContentType())
	req.Header.Set("Sec-Fetch-Site", "same-origin")
	resp, err := e.client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	page, _ := io.ReadAll(resp.Body)
	if !strings.Contains(string(page), "1 imported") {
		t.Fatalf("status %d: %s", resp.StatusCode, page)
	}
}
