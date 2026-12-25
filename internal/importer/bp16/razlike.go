package bp16

import (
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
	"time"

	"gocop/internal/models"
	"gocop/internal/repository"
)

// Usporedba već uvezenog zapisa s BP16. Ispravak u staroj evidenciji uvoz ne
// prepisuje, nego ga ispiše: i kad se promijenio tekst i kad se promijenilo
// kome, kada ili gdje zapis pripada. Kad se BP16 ugasi, to je jedini trag.

// polje je jedan podatak zapisa kako stoji u BP16 i u goCOP-u
type polje struct{ naziv, bp16, gocop string }

// opisRazlike nabraja polja koja se razlikuju; prazan kad razlike nema
func opisRazlike(polja []polje) string {
	var out []string
	for _, p := range polja {
		if p.bp16 != p.gocop {
			out = append(out, fmt.Sprintf("%s BP16 %s, goCOP %s", p.naziv, iliCrtica(p.bp16), iliCrtica(p.gocop)))
		}
	}
	return strings.Join(out, "; ")
}

// drugacije su nazivi polja koja se razlikuju, za zapise s dugim tekstom
func drugacije(polja []polje) string {
	var out []string
	for _, p := range polja {
		if p.bp16 != p.gocop {
			out = append(out, p.naziv)
		}
	}
	return strings.Join(out, ", ")
}

// razlike su razlike zapisa: duga polja samo nazivom, a kratka i s obje
// vrijednosti
func razlike(duga, kratka []polje) string {
	var out []string
	for _, s := range []string{drugacije(duga), opisRazlike(kratka)} {
		if s != "" {
			out = append(out, s)
		}
	}
	return strings.Join(out, "; ")
}

func iliCrtica(s string) string {
	if s == "" {
		return "–"
	}
	return s
}

func tekstBroja(n *int) string {
	if n == nil {
		return ""
	}
	return strconv.Itoa(*n)
}

// tekstTrenutka je „10. 5. 2025. 07:00” po našem vremenu
func tekstTrenutka(t time.Time) string { return t.In(models.Zagreb).Format("2. 1. 2006. 15:04") }

// tekstDana je „10. 5. 2025.” po našem vremenu
func tekstDana(t time.Time) string { return t.In(models.Zagreb).Format("2. 1. 2006.") }

// tekstDatuma je datum iz BP16 kao „10. 5. 2025.”; nečitljiv ostaje kako piše
func tekstDatuma(datum string) string {
	d := danEvidencije(strings.TrimSpace(datum))
	if d.IsZero() {
		return datum
	}
	return tekstDana(d)
}

// uredenJSON je zapis s karte bez razlika u razmacima i redu polja
func uredenJSON(s string) string {
	var v any
	if json.Unmarshal([]byte(s), &v) != nil {
		return s
	}
	b, _ := json.Marshal(v) // pročitan JSON uvijek se da i zapisati
	return string(b)
}

// osoba uspoređuje osobu iz BP16 s računom na kojem je zapis. Račun kojeg na
// popisu nema ne uspoređuje se.
func (o osobeBP16) osoba(oznaka, racun string) polje {
	k, ima := o.poRacunu[racun]
	if !ima {
		return polje{}
	}
	return polje{"osoba", o.imeIliOznaka(oznaka), urediIme(k.Ime)}
}

// imeIliOznaka je ime osobe, a kad je u zbirci osoba nema, njezina oznaka
func (o osobeBP16) imeIliOznaka(oznaka string) string {
	if ime := o.imena[oznaka]; ime != "" {
		return ime
	}
	return oznaka
}

// imeNaZapisu je ime s računa na kojem je zapis, a bez njega ime iz BP16
func (o osobeBP16) imeNaZapisu(oznaka, racun string) string {
	if k, ima := o.poRacunu[racun]; ima {
		return k.Ime
	}
	return o.imena[oznaka]
}

// razlikeObilaska je po čemu se preneseni obilazak razlikuje od BP16
func (u *uvozObilazaka) razlikeObilaska(o obilazakRow, z *models.Zadatak) string {
	km := func(d float64) string { return strings.Replace(strconv.FormatFloat(d, 'f', -1, 64), ".", ",", 1) }
	return razlike([]polje{
		{"zadatak", sredi(o.Opis), z.Tekst},
		{"odgovor", odgovorObilaska(o), z.Obavljeno},
		{"početak", sat(o.VrijemeOd), z.Od},
		{"svršetak", sat(o.VrijemeDo), z.Do},
		{"crtež na karti", uredenJSON(geometrija(o.Lokacija)), uredenJSON(z.Obuhvat)},
	}, []polje{
		{"dan", tekstDatuma(o.Datum), tekstDana(z.Za)},
		u.osobe.osoba(o.Dodijeljeno, z.UserID),
		{"kilometara", km(broj(o.Udaljenost)), km(z.Udaljenost)},
	})
}

// razlikePrijave je po čemu se prenesena prijava razlikuje od obavijesti.
// Mjesto na karti koje je prijava uzela s fotografije nije razlika.
func (u *uvozPrijava) razlikePrijave(o obavijestRow, izvor string, p *models.PrijavaSTerena) string {
	b := novaPrijava(o, izvor, KorisnikUvoza{}, u.deps.podrucje(o), o.kad, u.deps)
	b.Status, b.Vodotok = statusObavijesti(o.Status), vodotokObavijesti(o.NazivVodotoka, u.vode)
	b.Latitude, b.Longitude = tockaObavijesti(o)
	for _, s := range p.Slike {
		staviSlike(b, []slikaUvoza{{SlikaPrijave: s}})
	}
	dan := polje{"dan", tekstDana(o.kad), tekstDana(p.Datum)} // prijava pamti samo dan
	if !o.imaKad {
		dan = polje{}
	}
	return razlike([]polje{
		{"stanje", b.Status, p.Status},
		{"vrsta", b.Vrsta, p.Vrsta},
		{"naslov", b.Naslov, p.Naslov},
		{"opis", b.Opis, p.Opis},
		{"element", b.Element, p.Element},
		{"važnost", b.Vaznost, p.Vaznost},
		slikeKojihNema(o, izvor, p),
	}, []polje{
		u.osobe.osoba(o.UserCreated, p.UserID),
		{"branjeno područje", strconv.Itoa(b.AreaID), strconv.Itoa(p.AreaID)},
		{"voda", b.Vodotok, p.Vodotok},
		{"mjesto na karti", tekstMjesta(b), tekstMjesta(p)},
		dan,
	})
}

// slikeKojihNema su fotografije prijave kojih u BP16 nema: ondje su poslije
// uvoza zamijenjene ili maknute. Fotografija iz BP16 koja u goCOP još nije
// stigla nije razlika, jer je uvoz dopuni.
func slikeKojihNema(o obavijestRow, izvor string, p *models.PrijavaSTerena) polje {
	uBP16 := map[string]bool{}
	for _, sid := range slikeObavijesti(o) {
		uBP16[oznakaSlike(izvor, sid)] = true
	}
	var visak []string
	for _, sl := range p.Slike {
		if !uBP16[sl.ID] {
			visak = append(visak, sl.ID)
		}
	}
	return polje{"fotografije", "", strings.Join(visak, ", ")}
}

// tekstMjesta je mjesto prijave na karti, na metar točno; prazno kad ga nema
func tekstMjesta(p *models.PrijavaSTerena) string {
	if !p.ImaKoordinate() {
		return ""
	}
	return fmt.Sprintf("%.5f N %.5f E", *p.Latitude, *p.Longitude)
}

// razlikeUpisa je po čemu se upis dnevnika razlikuje od zapisa evidencije
func (u *uvozDnevnika) razlikeUpisa(r evRow, upisivac string, e models.JournalEntry) (string, error) {
	voda, err := u.lokacije.usporediVodu(r.NazivVode, e.MaintainedWaterID)
	return razlike([]polje{
		{"tekst", tekstPolja(r.Upis), e.Text},
		{"mjesto", tekstPolja(r.Lokacija), e.Place},
	}, []polje{
		{"dan", tekstDatuma(r.Datum), tekstDana(e.Date)},
		voda,
		{"upisivač", upisivac, e.UserName},
	}), err
}

// usporediVodu uspoređuje vodu zapisa evidencije s lokacijom upisa u
// dnevniku. Upis bez lokacije koja je u goCOP-u obrisana nije razlika.
func (l *lokacijeRadova) usporediVodu(voda *int, lokacija string) (polje, error) {
	id, naziv := l.ocekivana(voda)
	if id == lokacija {
		return polje{}, nil
	}
	if lokacija == "" {
		obrisana, err := obrisanoUKnjizi(l.ctx, l.deps.Knjiga, repository.EntityMaintainedWaters, id)
		if err != nil || obrisana {
			return polje{}, err
		}
	}
	return polje{"voda", naziv, l.postoje.nazivi[lokacija]}, nil
}

// ocekivana je oznaka i naziv lokacije na koju bi upis išao, bez stvaranja
// nove; prazna kad zapis vode nema
func (l *lokacijeRadova) ocekivana(voda *int) (id, naziv string) {
	if voda == nil || placeholder(l.vode[*voda].Voda) {
		return "", ""
	}
	naziv = strings.Join(strings.Fields(l.vode[*voda].Voda), " ")
	if z, ima := l.postojeca(naziv); ima {
		return z.id, naziv
	}
	return repository.MaintainedWaterID(l.deps.AreaID, naziv), naziv
}

// mjestoOcitanja uspoređuje objekt ili letvu na kojoj očitanje stoji
func (u *uvozOcitanja) mjestoOcitanja(b, g *models.Reading) polje {
	if b.StructureID == g.StructureID && (b.StructureID != "" || b.StationID == g.StationID) {
		return polje{}
	}
	naziv := u.nazivOcitanja(g)
	if naziv == "" {
		naziv = "drugo mjesto"
	}
	return polje{"objekt ili letva", u.nazivOcitanja(b), naziv}
}
