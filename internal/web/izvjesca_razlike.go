package web

import (
	"cmp"
	"fmt"
	"strings"

	"gocop/internal/models"
)

// RazlikaPolja je polje izvješća koje je u spremljenom drukčije nego u
// obrascu. Prazna vrijednost znači da polje nije upisano.
type RazlikaPolja struct {
	Naziv, Spremljeno, Upisano string
}

// poljeZaUsporedbu je naziv polja kakav stoji na obrascu i kako se čita
type poljeZaUsporedbu[T any] struct {
	naziv      string
	vrijednost func(T) string
}

// razlikePolja nabraja polja u kojima se spremljeno i upisano razlikuju, redom
// obrasca.
func razlikePolja[T any](polja []poljeZaUsporedbu[T], spremljeno, upisano T) []RazlikaPolja {
	var out []RazlikaPolja
	for _, p := range polja {
		if s, u := p.vrijednost(spremljeno), p.vrijednost(upisano); s != u {
			out = append(out, RazlikaPolja{Naziv: p.naziv, Spremljeno: s, Upisano: u})
		}
	}
	return out
}

// brojOsimNule: nula je na obrascu prazno polje
func brojOsimNule(n int) string {
	if n == 0 {
		return ""
	}
	return brojHR(n)
}

func povrsinaOsimNule(ha float64) string {
	if ha == 0 {
		return ""
	}
	return brojHRf(ha, 2)
}

func vodostajiRijecima(vodostaji []models.VodostajUIzvjescu) string {
	redovi := make([]string, 0, len(vodostaji))
	for _, v := range vodostaji {
		vrijednost := ""
		if v.Vrijednost != "" {
			vrijednost = v.Vrijednost + " " + v.Jedinica
		}
		if v.Napomena != "" {
			vrijednost += " (" + v.Napomena + ")"
		}
		redovi = append(redovi, strings.Join(strings.Fields(v.Postaja+" "+v.Sat+" "+cmp.Or(vrijednost, "—")), " "))
	}
	return strings.Join(redovi, "\n")
}

type dnevno = *models.DnevnoIzvjesce

var poljaDnevnogIzvjesca = []poljeZaUsporedbu[dnevno]{
	{"Stadij obrane", func(i dnevno) string { return i.Stadij.Label() }},
	{"Vodotok", func(i dnevno) string { return i.Sadrzaj.Vodotok }},
	{"Vodostaji (protoke)", func(i dnevno) string { return vodostajiRijecima(i.Sadrzaj.Vodostaji) }},
	{"Tendencija", func(i dnevno) string { return models.TendencijaNaziv(i.Sadrzaj.Tendencija) }},
	{"Pregled i ocjena stanja", func(i dnevno) string { return i.Sadrzaj.Pregled }},
	{"Provedene mjere i radnje", func(i dnevno) string { return i.Sadrzaj.Radnje }},
	{"Ugrađene vreće", func(i dnevno) string { return i.Sadrzaj.Vrece }},
	{"Ugrađeni materijal", func(i dnevno) string { return i.Sadrzaj.Materijal }},
	{"Nadvišenja i privremeni nasipi", func(i dnevno) string { return i.Sadrzaj.Nasipi }},
	{"Mobilne crpke", func(i dnevno) string { return i.Sadrzaj.Crpke }},
	{"Objekti za rasterećenje", func(i dnevno) string { return i.Sadrzaj.Objekti }},
	{"Pravne osobe: ljudi", func(i dnevno) string { return brojOsimNule(i.Sadrzaj.Pravne.Ljudi) }},
	{"Pravne osobe: kamioni", func(i dnevno) string { return brojOsimNule(i.Sadrzaj.Pravne.Kamioni) }},
	{"Pravne osobe: bageri", func(i dnevno) string { return brojOsimNule(i.Sadrzaj.Pravne.Bageri) }},
	{"Pravne osobe: komb. strojevi", func(i dnevno) string { return brojOsimNule(i.Sadrzaj.Pravne.KombStrojevi) }},
	{"Pravne osobe: utovarivači", func(i dnevno) string { return brojOsimNule(i.Sadrzaj.Pravne.Utovarivaci) }},
	{"Pravne osobe: buldožeri", func(i dnevno) string { return brojOsimNule(i.Sadrzaj.Pravne.Buldozeri) }},
	{"Pravne osobe: traktori", func(i dnevno) string { return brojOsimNule(i.Sadrzaj.Pravne.Traktori) }},
	{"Pravne osobe: brodovi", func(i dnevno) string { return brojOsimNule(i.Sadrzaj.Pravne.Brodovi) }},
	{"Pravne osobe: čamci", func(i dnevno) string { return brojOsimNule(i.Sadrzaj.Pravne.Camci) }},
	{"Pravne osobe: ostalo", func(i dnevno) string { return i.Sadrzaj.Pravne.Ostalo }},
	{"Policija", func(i dnevno) string { return brojOsimNule(i.Sadrzaj.Ostali.Policija) }},
	{"Vatrogasci", func(i dnevno) string { return brojOsimNule(i.Sadrzaj.Ostali.Vatrogasci) }},
	{"Hrvatska vojska", func(i dnevno) string { return brojOsimNule(i.Sadrzaj.Ostali.Vojska) }},
	{"HGSS", func(i dnevno) string { return brojOsimNule(i.Sadrzaj.Ostali.HGSS) }},
	{"Civilna zaštita", func(i dnevno) string { return brojOsimNule(i.Sadrzaj.Ostali.CivilnaZastita) }},
	{"Crveni križ", func(i dnevno) string { return brojOsimNule(i.Sadrzaj.Ostali.CrveniKriz) }},
	{"Druge pravne osobe i građani", func(i dnevno) string { return i.Sadrzaj.Ostali.Drugi }},
	{"Poplavljena naselja", func(i dnevno) string { return i.Sadrzaj.Poplavljeno.Naselja }},
	{"Poplavljeno: ljudi", func(i dnevno) string { return brojOsimNule(i.Sadrzaj.Poplavljeno.Ljudi) }},
	{"Poplavljeno: stambeni objekti", func(i dnevno) string { return brojOsimNule(i.Sadrzaj.Poplavljeno.Stambeni) }},
	{"Poplavljeno: industrijski objekti", func(i dnevno) string { return brojOsimNule(i.Sadrzaj.Poplavljeno.Industrijski) }},
	{"Poplavljeno: farme", func(i dnevno) string { return brojOsimNule(i.Sadrzaj.Poplavljeno.Farme) }},
	{"Poplavljeno: infrastruktura", func(i dnevno) string { return i.Sadrzaj.Poplavljeno.Infrastruktura }},
	{"Poplavljene šumske površine (ha)", func(i dnevno) string { return povrsinaOsimNule(i.Sadrzaj.Poplavljeno.SumskeHa) }},
	{"Poplavljene poljoprivredne površine (ha)", func(i dnevno) string { return povrsinaOsimNule(i.Sadrzaj.Poplavljeno.PoljoprivredneHa) }},
	{"Ostale poplavljene površine (ha)", func(i dnevno) string { return povrsinaOsimNule(i.Sadrzaj.Poplavljeno.OstaleHa) }},
	{"Evakuirana naselja", func(i dnevno) string { return i.Sadrzaj.Evakuacija.Naselja }},
	{"Evakuirano ljudi", func(i dnevno) string { return brojOsimNule(i.Sadrzaj.Evakuacija.Ljudi) }},
	{"Evakuirano kućanstava", func(i dnevno) string { return brojOsimNule(i.Sadrzaj.Evakuacija.Kucanstava) }},
	{"Evakuirane životinje", func(i dnevno) string { return i.Sadrzaj.Evakuacija.Zivotinje }},
}

type sektorsko = *models.SektorskoIzvjesce

var poljaSektorskogIzvjesca = []poljeZaUsporedbu[sektorsko]{
	{"Hidrometeorološki uvjeti", func(i sektorsko) string { return i.Sadrzaj.Hidrometeo }},
	{"Oštećenja i kritična mjesta", func(i sektorsko) string { return i.Sadrzaj.Ostecenja }},
	{"Provedene mjere i radnje", func(i sektorsko) string { return i.Sadrzaj.Mjere }},
	{"Objekti za rasterećenje", func(i sektorsko) string { return i.Sadrzaj.Objekti }},
	{"Poplavljena područja", func(i sektorsko) string { return i.Sadrzaj.Poplavljeno }},
	{"Evakuacije", func(i sektorsko) string { return i.Sadrzaj.Evakuacija }},
	{"Ocjena i napomena", func(i sektorsko) string { return i.Sadrzaj.Napomena }},
	{"Uključena izvješća dionica", func(i sektorsko) string { return dionicePregleda(i.Sadrzaj.Pregled) }},
	{"Uključeni zapisi iz dnevnika COP-a", func(i sektorsko) string { return zapisiRijecima(i.Sadrzaj.Zapisi) }},
}

func dionicePregleda(p models.SektorskiPregled) string {
	var sifre []string
	for _, podrucje := range p.Podrucja {
		for _, d := range podrucje.Dionice {
			sifre = append(sifre, d.Code)
		}
	}
	return strings.Join(sifre, ", ")
}

func zapisiRijecima(zapisi []models.ZapisUIzvjescu) string {
	redovi := make([]string, 0, len(zapisi))
	for _, z := range zapisi {
		redovi = append(redovi, fmt.Sprintf("%s %s", z.Vrijeme, z.Tekst))
	}
	return strings.Join(redovi, "\n")
}
