// Package brisanjekanala daje razmjeni goCOP-ove korake brisanja kanala:
// koje tablice površine pripadaju kanalu očitanja, dnevnika, vodočuvarskih
// listova i prijava, i koji njihovi redci ostaju jer su nastali na ovom
// računalu (Odluke (13. 10. 2026.)). Razmjena (peers) tablice goCOP-a ne
// zna; program koracima prijavi brisanje jednom, prije pokretanja
// razmjene (Prijavi).
package brisanjekanala

import (
	"database/sql"
	"fmt"

	"gocop/internal/ledger"
	"gocop/internal/peers"
	"gocop/internal/repository"
)

// UvijekObnovi su entiteti čiji se zapisi nastali ovdje nakon brisanja
// uvijek vrate iz knjige. Dnevni list i izvornik slažu se iz cijele
// povijesti zapisa, a list kasnijeg potpisa na površini stoji pod drugom
// oznakom nego u knjizi (dvojnik, apply_vodocuvarski_dvojnici.go), pa ga
// koraci brisanja ne prepoznaju kao nastao ovdje.
var UvijekObnovi = []string{"vodocuvarski_listovi", "vodocuvarski_izvornici"}

// vezeRoditeljaKanala su veze djece dnevnika na njihov dnevnik u istom
// kanalu: kad drugo računalo obriše dnevnik, a ovo računalo ima vlastito
// dijete, brisanje kanala čuva spomenik dnevnika da se dijete nakon
// brisanja i ponovnog pokretanja ne vrati bez dnevnika.
var vezeRoditeljaKanala = []peers.VezaRoditelja{
	{Dijete: "journal_sheets", Stupac: "journal_id", Roditelj: "journals"},
	{Dijete: "journal_entries", Stupac: "journal_id", Roditelj: "journals"},
	{Dijete: "dezurstva", Stupac: "journal_id", Roditelj: "journals"},
}

// Spomenici kažu što piše u vlastitom spomeniku zapisa nastalog ovdje koji
// je drugo računalo obrisalo. Svaka tablica iz koraka brisanja mora biti
// ovdje (TestSvakiEntitetImaPraviloSpomenika). Dnevni list, njegov izvornik,
// dnevnik i dežurstvo imaju svoje pravilo, po uzoru na primjenu na
// površinu, jer za njih svako brisanje ne vrijedi.
var Spomenici = map[string]peers.SpomenikZapisa{
	repository.EntityVodocuvarski:          repository.SpomenikLista,
	repository.EntityVodocuvarskiIzvornici: repository.SpomenikIzvornikaLista,
	repository.EntityJournals:              repository.SpomenikDnevnika,
	repository.EntityDezurstva:             repository.SpomenikDezurstva,
	repository.EntityReadings:              peers.NasSadrzaj,
	repository.EntityOdbacena:              peers.NasSadrzaj,
	repository.EntityPrijave:               peers.NasSadrzaj,
	repository.EntityPrijaveIzvornici:      peers.NasSadrzaj,
	repository.EntityJournalSheets:         peers.NasSadrzaj,
	repository.EntityJournalEntries:        peers.NasSadrzaj,
	repository.EntityJournalIzvornici:      peers.NasSadrzaj,
	repository.EntityDnevnaIzvjesca:        peers.NasSadrzaj,
	repository.EntitySektorskaIzvjesca:     peers.NasSadrzaj,
	repository.EntityZadaci:                peers.NasSadrzaj,
}

// Prijava su goCOP-ovi koraci brisanja kanala
func Prijava() peers.PrijavaBrisanja {
	return peers.PrijavaBrisanja{Za: koraciKanala, UvijekObnovi: UvijekObnovi, Spomenici: Spomenici, VezeRoditelja: vezeRoditeljaKanala}
}

// Prijavi prijavi goCOP-ove korake brisanja kanala na servisu razmjene.
// Zove se jednom, prije Serve; bez prijave se nijedan kanal ne da obrisati.
func Prijavi(s *peers.Service) error {
	return s.PrijaviBrisanje(Prijava())
}

// koraciKanala su koraci jednog kanala; false za kanal vrste koja se ne
// briše
func koraciKanala(kanal string) (peers.KoraciKanala, bool) {
	vrsta, _, _ := ledger.SplitChannel(kanal)
	koraci := koraciBrisanja(vrsta)
	if koraci == nil {
		return peers.KoraciKanala{}, false
	}
	return peers.KoraciKanala{Koraci: koraci, Argumenti: argumentiKanala(kanal)}, true
}

// argumentiKanala su @podrucje i @godina kanala vrsta/područje/godina;
// godina ide kao tekst, jer se uspoređuje s početkom datuma. @kanal i
// @cvor daje razmjena.
func argumentiKanala(kanal string) []any {
	_, podrucje, godina := ledger.SplitChannel(kanal)
	return []any{sql.Named("podrucje", podrucje), sql.Named("godina", fmt.Sprint(godina))}
}

// koraciBrisanja su tablice površine jedne vrste kanala, djeca prije
// roditelja; nil za vrstu koja se ne briše (npr. arhiva: paket arhive
// vodostaja s računala se ne briše)
func koraciBrisanja(vrsta string) []peers.KorakBrisanja {
	switch vrsta {
	case ledger.ChannelReadings:
		return koraciOcitanja()
	case ledger.ChannelJournals:
		return koraciDnevnika()
	case ledger.ChannelVodocuvar:
		return koraciVodocuvara()
	case ledger.ChannelPrijave:
		return koraciPrijava()
	}
	return nil
}

// korak je korak brisanja tablice: redci kanala i uvjet za one koji ostaju
func korak(tablica, uKanalu, ostaje string) peers.KorakBrisanja {
	return peers.KorakBrisanja{Tablica: tablica, UKanalu: uKanalu, Ostaje: ostaje}
}

// korakKljuca je korak brisanja tablice čiji stupac oznake zapisa nije "id".
func korakKljuca(tablica, stupacID, uKanalu, ostaje string) peers.KorakBrisanja {
	return peers.KorakBrisanja{Tablica: tablica, UKanalu: uKanalu, Ostaje: ostaje, StupacID: stupacID}
}

// koraciOcitanja: uz očitanja i zapisi o vrijednostima odbačenima izvan
// raspona, koji putuju u istom kanalu (Odluke (8. 10. 2026.), pitanje 21).
// Tablica odbačenih kanal ne pamti, pa se njezin redak nalazi po verziji u
// knjizi.
func koraciOcitanja() []peers.KorakBrisanja {
	return []peers.KorakBrisanja{
		korak("odbacena_ocitanja", `id IN (SELECT entity_id FROM record_versions WHERE channel = @kanal AND entity = 'odbacena_ocitanja')`,
			peers.UvjetVlastito("odbacena_ocitanja", "odbacena_ocitanja.id")),
		korak("readings", `channel = @kanal`, peers.UvjetVlastito("readings", "readings.id")),
	}
}

// koraciDnevnika: uz dnevnik idu tablice čiji zapisi putuju u kanalu svog
// dnevnika. Dnevnik ostaje i kad je ovdje nastao samo neki njegov list, upis
// ili izvješće, jer bez dnevnika oni nemaju gdje stajati (listovi i upisi se
// s dnevnikom brišu i sami). Dežurstva nemaju strani ključ u bazi, pa se
// siroto dežurstvo bez dnevnika na površini nalazi i po verziji u knjizi te
// ne ostaje bez svog dnevnika.
func koraciDnevnika() []peers.KorakBrisanja {
	djeca := []struct{ tablica, id string }{
		{"journal_sheets", "id"}, {"journal_entries", "id"}, {"journal_izvornici", "journal_id"},
		{"dnevna_izvjesca", "id"}, {"dezurstva", "id"}, {"sektorska_izvjesca", "id"},
	}
	var koraci []peers.KorakBrisanja
	ostajeDnevnik := peers.UvjetVlastito("journals", "journals.id")
	for _, d := range djeca {
		uKanalu := `journal_id IN (SELECT id FROM journals WHERE channel = @kanal)`
		ostaje := peers.UvjetVlastito(d.tablica, d.tablica+"."+d.id)
		if d.tablica == "dezurstva" {
			uKanalu += ` OR id IN (SELECT entity_id FROM record_versions WHERE channel = @kanal AND entity = 'dezurstva')`
			ostaje += ` AND EXISTS (SELECT 1 FROM journals j WHERE j.id = dezurstva.journal_id)`
		}
		koraci = append(koraci, korakKljuca(d.tablica, d.id, uKanalu, ostaje))
		ostajeDnevnik += " OR EXISTS (SELECT 1 FROM " + d.tablica + " c WHERE c.journal_id = journals.id AND " + peers.UvjetVlastito(d.tablica, "c."+d.id) + ")"
	}
	return append(koraci, korak("journals", `channel = @kanal`, ostajeDnevnik))
}

// listoviKanala su dnevni listovi područja i godine kanala
const listoviKanala = `SELECT id FROM vodocuvarski_listovi WHERE area_id = @podrucje AND substr(datum, 1, 4) = @godina`

// zadaciKanala su zadaci čija je zadnja verzija u kanalu. Zadatak ne nosi
// kanal, a list dobiva tek kad se zatvori (list_id je do tada prazan), i
// to list dana zatvaranja, koji može biti u drugoj godini. Kanal zadatka
// računa se iz dana za koji je planiran (zadatakChannel), pa se ovdje
// čita iz knjige, kao za odbačena očitanja.
var zadaciKanala = `SELECT z.entity_id FROM record_versions z WHERE z.channel = @kanal AND z.entity = 'vodocuvarski_zadaci'
	AND z.version_id = (SELECT MAX(m.version_id) FROM record_versions m WHERE m.entity = z.entity AND m.entity_id = z.entity_id AND ` + ledger.UvjetVremena("m.created_at") + `)`

func koraciVodocuvara() []peers.KorakBrisanja {
	return []peers.KorakBrisanja{
		korakKljuca("vodocuvarski_izvornici", "list_id", `list_id IN (`+listoviKanala+`)`, peers.UvjetVlastito("vodocuvarski_izvornici", "vodocuvarski_izvornici.list_id")),
		korak("vodocuvarski_zadaci", `id IN (`+zadaciKanala+`)`, peers.UvjetVlastito("vodocuvarski_zadaci", "vodocuvarski_zadaci.id")),
		korak("vodocuvarski_listovi", `area_id = @podrucje AND substr(datum, 1, 4) = @godina`, peers.UvjetVlastito("vodocuvarski_listovi", "vodocuvarski_listovi.id")),
	}
}

func koraciPrijava() []peers.KorakBrisanja {
	return []peers.KorakBrisanja{
		korakKljuca("prijave_izvornici", "prijava_id", `prijava_id IN (SELECT id FROM prijave WHERE area_id = @podrucje AND substr(datum, 1, 4) = @godina)`,
			peers.UvjetVlastito("prijave_izvornici", "prijave_izvornici.prijava_id")),
		korak("prijave", `area_id = @podrucje AND substr(datum, 1, 4) = @godina`, peers.UvjetVlastito("prijave", "prijave.id")),
	}
}
