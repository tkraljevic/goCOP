package web

import (
	"fmt"
	"slices"
	"strings"
	"time"

	"gocop/internal/models"
)

// najviseCekajuDopunu je koliko naziva letvi koje čekaju dopunu datoteka
// stane na karticu Svježa arhiva prije sažetka „i još N”.
const najviseCekajuDopunu = 5

// SvjezaArhiva je sažetak svježe arhive za karticu u Izvorima arhive: na
// računalu koje preuzima izvore zadnje ulaganje, paketi koje je izdalo i
// letve koje čekaju dopunu datoteka, a na ostalima zadnji paket arhive koji
// je stigao.
type SvjezaArhiva struct {
	Ulaze         bool // ovo računalo ulaže svježe podatke
	Ulozeno       time.Time
	Letvi, Tocaka int
	Izdano        time.Time
	Paketa        int
	CekajuDopunu  []string // letve čija je gradnja stala jer su datoteke starije od primljenog paketa

	Primljeno      time.Time // zadnji primljeni paket, na računalu koje ne ulaže
	PrimljenoLetvi int
}

// SetSvjezaArhiva postavlja odakle stranica Izvora arhive čita stanje
// svježe arhive.
func (s *Server) SetSvjezaArhiva(f func() SvjezaArhiva) { s.svjeza = f }

// stanjeSvjezeArhive je stanje za stranicu; nil kad ga program ne daje.
func (s *Server) stanjeSvjezeArhive() *SvjezaArhiva {
	if s.svjeza == nil {
		return nil
	}
	v := s.svjeza()
	return &v
}

// ZadnjeUlaganje je redak „Zadnje ulaganje”: 25. 11. 2026. u 00:15 · 63
// letve, 70 točaka.
func (a SvjezaArhiva) ZadnjeUlaganje() string {
	if a.Ulozeno.IsZero() {
		return "još nije bilo"
	}
	return fmt.Sprintf("%s · %d %s, %d %s", a.Ulozeno.In(models.Zagreb).Format("2. 1. 2006. u 15:04"),
		a.Letvi, models.UzBrojHR(a.Letvi, "letva", "letve", "letvi"),
		a.Tocaka, models.UzBrojHR(a.Tocaka, "točka", "točke", "točaka"))
}

// PaketiOstalima je redak „Paketi ostalima”.
func (a SvjezaArhiva) PaketiOstalima() string {
	pravilo := "najviše jednom tjedno po letvi, odmah kad je promjena velika"
	if a.Izdano.IsZero() {
		return pravilo + "; još nijedan"
	}
	return fmt.Sprintf("%s; zadnji %s (%d %s)", pravilo, a.Izdano.In(models.Zagreb).Format("2. 1. 2006."),
		a.Paketa, models.UzBrojHR(a.Paketa, "paket", "paketa", "paketa"))
}

// ZadnjiPaket je redak „Zadnji paket” na računalu koje ne ulaže.
func (a SvjezaArhiva) ZadnjiPaket() string {
	if a.Primljeno.IsZero() {
		return "još nije stigao"
	}
	return fmt.Sprintf("%s · %d %s", a.Primljeno.In(models.Zagreb).Format("2. 1. 2006."),
		a.PrimljenoLetvi, models.UzBrojHR(a.PrimljenoLetvi, "letva", "letve", "letvi"))
}

// CekajuDopunuTekst je redak „Čekaju dopunu” na kartici Svježa arhiva: broj
// letvi, najviše pet naziva po abecedi pa „i još N” i kratka uputa; prazan
// kad nijedna letva ne čeka dopunu datoteka.
func (a SvjezaArhiva) CekajuDopunuTekst() string {
	n := len(a.CekajuDopunu)
	if n == 0 {
		return ""
	}
	imena := slices.Clone(a.CekajuDopunu)
	slices.Sort(imena)
	popis := strings.Join(imena, ", ")
	if n > najviseCekajuDopunu {
		popis = fmt.Sprintf("%s i još %d", strings.Join(imena[:najviseCekajuDopunu], ", "), n-najviseCekajuDopunu)
	}
	return fmt.Sprintf("%d %s (%s). Dopuni datoteke u stablu ili pri uvozu niza odaberi zamjenu.",
		n, models.UzBrojHR(n, "letva", "letve", "letvi"), popis)
}
