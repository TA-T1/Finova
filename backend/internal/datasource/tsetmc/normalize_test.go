package tsetmc

import (
	"context"
	"os"
	"strings"
	"testing"
)

// Arabic yeh, alef maksura and kaf, which TSETMC sends and no parsed symbol or
// name may keep.
const arabicLetters = "يىك"

func checkPersian(t *testing.T, values ...string) {
	t.Helper()
	for _, v := range values {
		if strings.ContainsAny(v, arabicLetters) {
			t.Errorf("%q still has Arabic letters", v)
		}
	}
}

func readSample(t *testing.T, path string) []byte {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.ContainsAny(string(b), arabicLetters) {
		t.Fatalf("sample %s has no Arabic letters, so it tests nothing", path)
	}
	return b
}

func TestOptionMarketWatchNormalizesText(t *testing.T) {
	srv := serve(t, readSample(t, realSample))
	rows, err := newTestClient(srv).OptionMarketWatch(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) == 0 {
		t.Fatal("no rows")
	}
	for _, r := range rows {
		checkPersian(t, r.UnderlyingSymbol)
		if r.Call != nil {
			checkPersian(t, r.Call.Symbol, r.Call.Name)
		}
		if r.Put != nil {
			checkPersian(t, r.Put.Symbol, r.Put.Name)
		}
	}
}

func TestFetchMarketNormalizesText(t *testing.T) {
	srv := serveRoutes(t, map[string][]byte{
		"/Instrument/GetInstrumentOptionMarketWatch/0": readSample(t, realSample),
		"/ClosingPrice/GetMarketWatch":                 readSample(t, realWatch),
	})
	snap, err := newTestClient(srv).FetchMarket(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range snap.Contracts {
		checkPersian(t, c.Symbol, c.UnderlyingSymbol)
	}
	for _, u := range snap.Underlyings {
		checkPersian(t, u.Symbol, u.Name)
	}
}

func TestInstrumentInfoNormalizesTextButNotIDs(t *testing.T) {
	// Arabic kaf and yeh in every text field; the ids must come through as sent.
	body := []byte(`{"instrumentInfo":{"insCode":" 123 ","lVal18AFC":"كاريس ",
		"lVal30":"صندوق‌ كاريس","cIsin":"IRT1KRIS0001",
		"sector":{"cSecVal":"68 ","lSecVal":"صندوق سرمايه"}}}`)
	srv := serveRoutes(t, map[string][]byte{"/Instrument/GetInstrumentInfo/123": body})
	info, err := newTestClient(srv).InstrumentInfo(context.Background(), "123")
	if err != nil {
		t.Fatal(err)
	}
	if want := "کاریس"; info.Symbol != want {
		t.Errorf("symbol = %q, want %q", info.Symbol, want)
	}
	if want := "صندوق کاریس"; info.Name != want {
		t.Errorf("name = %q, want %q", info.Name, want)
	}
	checkPersian(t, info.SectorName)
	if info.InsCode != "123" || info.ISIN != "IRT1KRIS0001" || info.SectorCode != "68" {
		t.Errorf("ids changed: %+v", info)
	}
}
