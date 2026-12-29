package model

import (
	"sort"
	"testing"
	"time"
)

func TestSortKey_OrderIsChronological(t *testing.T) {
	id := "8f14e45f-ceea-4c6a-a1b2-3d4e5f6a7b8c"
	times := []time.Time{
		time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC),
		time.Date(2026, 1, 2, 3, 4, 5, 1, time.UTC),           // 1 ns depois
		time.Date(2026, 1, 2, 3, 4, 5, 500_000_000, time.UTC), // fração de segundo
		time.Date(2026, 1, 2, 3, 4, 6, 0, time.UTC),
		time.Date(2026, 12, 31, 23, 59, 59, 999_999_999, time.UTC),
	}
	keys := make([]string, len(times))
	for i, ts := range times {
		keys[i] = SortKey(ts, id)
	}
	if !sort.StringsAreSorted(keys) {
		t.Errorf("a ordem alfabética das sort keys deveria ser a cronológica: %v", keys)
	}
}

func TestSortKey_NormalizesTimezone(t *testing.T) {
	id := "8f14e45f-ceea-4c6a-a1b2-3d4e5f6a7b8c"
	brt := time.FixedZone("BRT", -3*3600)
	a := SortKey(time.Date(2026, 12, 15, 7, 30, 0, 0, brt), id)
	b := SortKey(time.Date(2026, 12, 15, 10, 30, 0, 0, time.UTC), id)
	if a != b {
		t.Errorf("mesmo instante deveria gerar a mesma chave: %s != %s", a, b)
	}
}

func TestMonthPrefix(t *testing.T) {
	if got := MonthSKPrefix(time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)); got != "TS#2026-12-" {
		t.Errorf("prefixo = %q", got)
	}
}

func TestToken_RoundTripAndRejections(t *testing.T) {
	sk := SortKey(time.Date(2026, 12, 15, 10, 30, 0, 0, time.UTC), "8f14e45f-ceea-4c6a-a1b2-3d4e5f6a7b8c")
	got, err := DecodeToken(EncodeToken(sk))
	if err != nil || got != sk {
		t.Fatalf("round trip falhou: %q, %v", got, err)
	}
	for _, bad := range []string{"", "!!!", EncodeToken("DEV#x"), EncodeToken(sk + "x"), EncodeToken("LOCK")} {
		if _, err := DecodeToken(bad); err == nil {
			t.Errorf("token %q deveria ser rejeitado", bad)
		}
	}
}
