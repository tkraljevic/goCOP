package peers

import (
	"database/sql"
	"errors"
	"fmt"
	"strings"

	"gocop/internal/ledger"
)

// Spojnica brisanja kanala: aplikacija kaže koje tablice površine pripadaju
// kanalu i koji njihovi redci ostaju jer su nastali ovdje, a razmjena iz
// istih koraka i broji (PregledBrisanja) i briše (PurgeChannel). Tako
// pregled ne može obećati drukčije od onoga što se obriše, ma koje tablice
// aplikacija imala (Odluke (10. 12. 2026.), deklarativni koraci).

// KorakBrisanja je jedna tablica površine u kanalu. UKanalu je SQL uvjet za
// retke kanala, a Ostaje uvjet za one od njih koji ostaju jer su nastali
// ovdje (obično UvjetVlastito). Uvjeti smiju koristiti imenovane parametre
// @kanal i @cvor, koje daje razmjena, i one iz KoraciKanala.Argumenti.
type KorakBrisanja struct {
	Tablica string
	UKanalu string
	Ostaje  string
}

// KoraciKanala su tablice jednog kanala, djeca prije roditelja, i dodatni
// imenovani parametri njihovih uvjeta (sql.Named)
type KoraciKanala struct {
	Koraci    []KorakBrisanja
	Argumenti []any
}

// PrijavaBrisanja je ono što aplikacija daje brisanju kanala. Za vraća
// korake kanala, a false za kanal koji se s računala ne briše (npr. vrsta
// koju aplikacija ne zna). UvijekObnovi su entiteti čiji se vlastiti zapisi
// u kanalu nakon brisanja uvijek vrate iz knjige, jer se na površini slažu
// iz cijele povijesti zapisa (u goCOP-u dnevni listovi i izvornici
// vodočuvara).
type PrijavaBrisanja struct {
	Za           func(kanal string) (KoraciKanala, bool)
	UvijekObnovi []string
}

// ErrBrisanjePrijavljeno: brisanje kanala na ovom čvoru je već prijavljeno
var ErrBrisanjePrijavljeno = errors.New("brisanje kanala je već prijavljeno")

// PrijaviBrisanje postavi korake brisanja kanala. Prijavljuje se jednom,
// prije Serve; druga prijava vraća ErrBrisanjePrijavljeno.
func (s *Service) PrijaviBrisanje(p PrijavaBrisanja) error {
	if p.Za == nil {
		return errors.New("prijava brisanja bez koraka (Za)")
	}
	if !s.brisanje.CompareAndSwap(nil, &p) {
		return ErrBrisanjePrijavljeno
	}
	return nil
}

// prijavaBrisanja je prijava aplikacije, a bez nje ugrađena
func (s *Service) prijavaBrisanja() *PrijavaBrisanja {
	if p := s.brisanje.Load(); p != nil {
		return p
	}
	return &ugradjenoBrisanje
}

// brise kaže briše li prijava kanal
func (p *PrijavaBrisanja) brise(kanal string) bool {
	_, brise := p.Za(kanal)
	return brise
}

// UvjetVlastito je uvjet da zapis ima barem jednu verziju koju je napisao
// ovaj čvor, u bilo kojem kanalu; idIzraz je stupac s oznakom zapisa
// (npr. "readings.id"). Plus ispred node_id drži upit na indeksu po
// zapisu: bez njega SQLite zna izabrati indeks po čvoru i za svaki redak
// proći sve verzije ovog čvora (na kopiji baze laptopa 36 s umjesto 3 ms).
func UvjetVlastito(entitet, idIzraz string) string {
	return "EXISTS (SELECT 1 FROM record_versions v WHERE v.entity = '" + entitet + "' AND v.entity_id = " + idIzraz + " AND +v.node_id = @cvor)"
}

// argumentiKoraka su imenovani parametri uvjeta u koracima brisanja: @kanal,
// dodatni iz prijave i @cvor
func argumentiKoraka(kanal string, dodatni []any, cvor string) []any {
	args := append([]any{sql.Named("kanal", kanal)}, dodatni...)
	return append(args, sql.Named("cvor", cvor))
}

// upitZaObnovu su zapisi koje nakon brisanja treba vratiti iz knjige:
// zapisi s vlastitom verzijom i tuđom u kanalu, kojima brisanje odnese
// tuđe izmjene, i svi vlastiti zapisi entiteta iz uvijek. Entiteti idu u
// upit kao tekst, a ne kao parametri, da upit ostane isti kao prije
// spojnice (s parametrima se mijenja plan upita).
func upitZaObnovu(uvijek []string) string {
	navodi := make([]string, len(uvijek))
	for i, e := range uvijek {
		navodi[i] = "'" + strings.ReplaceAll(e, "'", "''") + "'"
	}
	return `SELECT DISTINCT t.entity, t.entity_id FROM record_versions t
	WHERE t.channel = @kanal AND (
	  (t.node_id <> @cvor AND EXISTS (SELECT 1 FROM record_versions o WHERE o.entity = t.entity AND o.entity_id = t.entity_id AND +o.node_id = @cvor))
	  OR (t.node_id = @cvor AND t.entity IN (` + strings.Join(navodi, ", ") + `)))`
}

// ugradjenoBrisanje su koraci goCOP-ovih kanala dok ih goCOP ne prijavi
// sam. PRIVREMENO (N05, kao DopuniZnanje): koraci sele u goCOP-ov paket i
// prijavljuju se iz programa, a ovo se tada briše.
//
// Dnevni list i izvornik slažu se iz cijele povijesti zapisa, a list
// kasnijeg potpisa na površini stoji pod drugom oznakom nego u knjizi
// (dvojnik, apply_vodocuvarski_dvojnici.go), pa ga koraci brisanja ne
// prepoznaju kao nastao ovdje; zato se uvijek obnavljaju.
var ugradjenoBrisanje = PrijavaBrisanja{
	Za: func(kanal string) (KoraciKanala, bool) {
		vrsta, _, _ := ledger.SplitChannel(kanal)
		koraci := koraciBrisanja(vrsta)
		if koraci == nil {
			return KoraciKanala{}, false
		}
		return KoraciKanala{Koraci: koraci, Argumenti: argumentiPodrucja(kanal)}, true
	},
	UvijekObnovi: []string{"vodocuvarski_listovi", "vodocuvarski_izvornici"},
}

// argumentiPodrucja su @podrucje i @godina kanala vrsta/područje/godina;
// godina ide kao tekst, jer se uspoređuje s početkom datuma
func argumentiPodrucja(kanal string) []any {
	_, podrucje, godina := ledger.SplitChannel(kanal)
	return []any{sql.Named("podrucje", podrucje), sql.Named("godina", fmt.Sprint(godina))}
}
