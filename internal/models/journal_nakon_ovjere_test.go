package models

import (
	"testing"
	"time"
)

// Zapis upisan nakon ovjere dnevnika nosi oznaku; zapis iz vremena prije
// ovjere i zapis u neovjerenom dnevniku ne nose (Odluke (30. 10. 2026.))
func TestZapisNakonOvjere(t *testing.T) {
	ovjera := time.Date(2026, 10, 30, 14, 0, 0, 0, time.UTC)
	zapis := func(kad time.Time) JournalEntry { return JournalEntry{CreatedAt: kad} }
	ovjeren := Journal{ZakljucenoAt: &ovjera}
	for _, s := range []struct {
		opis   string
		j      Journal
		e      JournalEntry
		oznaka bool
	}{
		{"upisan poslije ovjere", ovjeren, zapis(ovjera.Add(time.Minute)), true},
		{"upisan prije ovjere", ovjeren, zapis(ovjera.Add(-time.Minute)), false},
		{"upisan u trenutku ovjere", ovjeren, zapis(ovjera), false},
		{"dnevnik nije ovjeren", Journal{}, zapis(ovjera.Add(time.Hour)), false},
	} {
		if got := s.j.ZapisNakonOvjere(s.e); got != s.oznaka {
			t.Errorf("%s: oznaka %v, očekivano %v", s.opis, got, s.oznaka)
		}
	}
}

// Zapis iz vremena prije ovjere koji je izmijenjen ili storniran nakon nje
// nosi oznaku izmjene; neizmijenjen zapis, novi zapis i zapis neovjerenog
// dnevnika je ne nose
func TestZapisIzmijenjenNakonOvjere(t *testing.T) {
	ovjera := time.Date(2026, 10, 30, 14, 0, 0, 0, time.UTC)
	zapis := func(upisan, izmijenjen time.Time) JournalEntry {
		return JournalEntry{CreatedAt: upisan, UpdatedAt: izmijenjen}
	}
	ovjeren := Journal{ZakljucenoAt: &ovjera}
	prije, poslije := ovjera.Add(-time.Hour), ovjera.Add(time.Hour)
	for _, s := range []struct {
		opis   string
		j      Journal
		e      JournalEntry
		oznaka bool
	}{
		{"izmijenjen poslije ovjere", ovjeren, zapis(prije, poslije), true},
		{"izmijenjen prije ovjere", ovjeren, zapis(prije, prije.Add(time.Minute)), false},
		{"novi zapis poslije ovjere", ovjeren, zapis(poslije, poslije.Add(time.Minute)), false},
		{"dnevnik nije ovjeren", Journal{}, zapis(prije, poslije), false},
	} {
		if got := s.j.ZapisIzmijenjenNakonOvjere(s.e); got != s.oznaka {
			t.Errorf("%s: oznaka %v, očekivano %v", s.opis, got, s.oznaka)
		}
	}
}

// Dnevnik ovjeren s popisom zapisa potpisanog PDF-a označava zapise izvan tog
// popisa kao „nije u ovjerenom PDF-u”; dnevnik ovjeren bez popisa (ranije
// izdanje) ostaje na pravilu vremena upisa.
func TestZapisNijeUOvjerenomPDF(t *testing.T) {
	ovjera := time.Date(2026, 10, 30, 14, 0, 0, 0, time.UTC)
	prije, poslije := ovjera.Add(-time.Hour), ovjera.Add(time.Hour)
	z := func(id string, upisan, izmijenjen time.Time) JournalEntry {
		return JournalEntry{ID: id, CreatedAt: upisan, UpdatedAt: izmijenjen}
	}

	sPopisom := Journal{ZakljucenoAt: &ovjera}
	sPopisom.PostaviOvjereneZapise([]JournalEntry{{ID: "z1"}})

	prazan := Journal{ZakljucenoAt: &ovjera}
	prazan.PostaviOvjereneZapise(nil)

	stari := Journal{ZakljucenoAt: &ovjera}

	for _, s := range []struct {
		opis                             string
		j                                Journal
		e                                JournalEntry
		nakon, nijeUPDF, izmijenjenNakon bool
	}{
		{"u PDF-u, neizmijenjen", sPopisom, z("z1", prije, prije), false, false, false},
		{"u PDF-u, upisan trenutak poslije vremena ovjere", sPopisom, z("z1", poslije, poslije), false, false, false},
		{"u PDF-u, izmijenjen poslije ovjere", sPopisom, z("z1", prije, poslije), false, false, true},
		{"nije u PDF-u, upisan prije ovjere", sPopisom, z("z2", prije, prije), false, true, false},
		{"nije u PDF-u, upisan prije i mijenjan poslije", sPopisom, z("z2", prije, poslije), false, true, false},
		{"nije u PDF-u, upisan poslije ovjere", sPopisom, z("z3", poslije, poslije), true, false, false},
		{"prazan ovjeren PDF, naknadni zapis prije ovjere", prazan, z("z1", prije, prije), false, true, false},
		{"ranija ovjera bez popisa, zapis prije ovjere", stari, z("z2", prije, prije), false, false, false},
		{"neovjeren dnevnik", Journal{}, z("z2", prije, prije), false, false, false},
	} {
		if g := s.j.ZapisNakonOvjere(s.e); g != s.nakon {
			t.Errorf("%s: ZapisNakonOvjere=%v, želim %v", s.opis, g, s.nakon)
		}
		if g := s.j.ZapisNijeUOvjerenomPDF(s.e); g != s.nijeUPDF {
			t.Errorf("%s: ZapisNijeUOvjerenomPDF=%v, želim %v", s.opis, g, s.nijeUPDF)
		}
		if g := s.j.ZapisIzmijenjenNakonOvjere(s.e); g != s.izmijenjenNakon {
			t.Errorf("%s: ZapisIzmijenjenNakonOvjere=%v, želim %v", s.opis, g, s.izmijenjenNakon)
		}
	}
}
