package web

import (
	"errors"
	"strings"
	"testing"

	"gocop/internal/service"
)

// Poruka nakon povlačenja prilika kaže da su vodostaji osvježeni samo kad
// je očitanje nađeno, a kad se očitanja ne daju pročitati, ne kaže da ih
// nema. Kad je greška na naslovnici (nema letve ili šifre nema u
// registru), kaže to, i kad su druge letve osvježene. Šifre su izmišljene.
func TestPorukaOsvjezenja(t *testing.T) {
	v := func(s service.VodostajiNaListu, bez ...string) service.Vodostaji {
		return service.Vodostaji{Stanje: s, BezRegistra: bez}
	}
	for _, s := range []struct {
		v     service.Vodostaji
		zelim string
	}{
		{v(service.VodostajiOsvjezeni), "Vremenske prilike i vodostaji su osvježeni."},
		{v(service.VodostajiBezOcitanja), "Vremenske prilike su osvježene. Vodostaji nisu mijenjani jer za letve s naslovnice nema očitanja."},
		{v(service.VodostajiBezLetve), "Vremenske prilike su osvježene. Vodostaji nisu mijenjani jer na naslovnici nema letve."},
		{v(service.VodostajiRucni), "Vremenske prilike su osvježene. Vodostaji nisu mijenjani jer su možda upisani rukom. Za nova očitanja isprazni polje Vodostaji i opet pritisni „Povuci vrijeme i vodostaje”."},
		{v(service.VodostajiBezRegistra, "PRIMJER"), "Vremenske prilike su osvježene. Vodostaji nisu mijenjani. Letve sa šifrom PRIMJER nema u registru. Provjeri naslovnicu."},
		{v(service.VodostajiOsvjezeni, "DRUGA"), "Vremenske prilike i vodostaji su osvježeni. Letve sa šifrom DRUGA nema u registru. Provjeri naslovnicu."},
		{v(service.VodostajiBezOcitanja, "DRUGA", "TRECA", "CETVRTA"), "Vremenske prilike su osvježene. Vodostaji nisu mijenjani jer za letve s naslovnice nema očitanja. Letava sa šiframa DRUGA, TRECA i CETVRTA nema u registru. Provjeri naslovnicu."},
	} {
		if p := porukaOsvjezenja(s.v, false); p != s.zelim {
			t.Errorf("%+v: %q", s.v, p)
		}
	}
	if p := porukaOsvjezenja(v(service.VodostajiNeCitaju), false); !strings.Contains(p, "sad ne daju pročitati") || strings.Contains(p, "nema očitanja") {
		t.Errorf("bez čitanja: %q", p)
	}
}

// Kad povlačenje ne uspije, poruka kaže i što je s vodostajima koje je
// osoba prije toga upisala ili ispraznila.
func TestPorukaNeuspjelogPovlacenja(t *testing.T) {
	greska := errors.New("vremenska usluga ne odgovara")
	for _, s := range []struct {
		dirani  bool
		upisano string
		zelim   string
	}{
		{false, "Primjerovo: 300 cm", "Vremenske prilike i nova očitanja nisu povučeni: vremenska usluga ne odgovara"},
		{true, "Primjerovo: 300 cm", "Vodostaji su spremljeni, ali vremenske prilike nisu povučene: vremenska usluga ne odgovara"},
		{true, "", "Polje Vodostaji sad je prazno. Vremenske prilike i nova očitanja nisu povučeni: vremenska usluga ne odgovara"},
	} {
		if p := porukaNeuspjelogPovlacenja(greska, s.dirani, s.upisano); p != s.zelim {
			t.Errorf("dirani %v, %q: %q", s.dirani, s.upisano, p)
		}
	}
}

// Kad je polje Vodostaji nakon povlačenja prazno, poruka to kaže umjesto
// „nisu mijenjani”.
func TestPorukaOsvjezenjaPraznoPolje(t *testing.T) {
	v := func(s service.VodostajiNaListu, bez ...string) service.Vodostaji {
		return service.Vodostaji{Stanje: s, BezRegistra: bez}
	}
	for _, s := range []struct {
		v     service.Vodostaji
		zelim string
	}{
		{v(service.VodostajiBezOcitanja), "Vremenske prilike su osvježene. Polje Vodostaji sad je prazno jer za letve s naslovnice nema očitanja."},
		{v(service.VodostajiBezLetve), "Vremenske prilike su osvježene. Polje Vodostaji sad je prazno jer na naslovnici nema letve."},
		{v(service.VodostajiNeCitaju), "Vremenske prilike su osvježene. Polje Vodostaji sad je prazno jer se vodostaji sad ne daju pročitati. Pokušaj ponovno malo kasnije."},
		{v(service.VodostajiBezRegistra, "PRIMJER"), "Vremenske prilike su osvježene. Polje Vodostaji sad je prazno. Letve sa šifrom PRIMJER nema u registru. Provjeri naslovnicu."},
		{v(service.VodostajiOsvjezeni), "Vremenske prilike i vodostaji su osvježeni."},
	} {
		if p := porukaOsvjezenja(s.v, true); p != s.zelim {
			t.Errorf("%+v: %q", s.v, p)
		}
	}
}
