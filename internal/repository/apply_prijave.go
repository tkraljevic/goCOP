package repository

import (
	"encoding/json"
	"time"

	"gocop/internal/ledger"
	"gocop/internal/models"
)

// Objavljena prijava s dva računala. Poslije objave prijava se mijenja na dva
// mjesta, a rade ih različite osobe: urudžba (klasa, urudžbeni broj i dan
// primitka) i rješenje (tko je i kad prijavu riješio). Verzija u knjizi je
// uvijek cijela prijava, pa bi od dvije izmjene nastale prije razmjene ostala
// samo kasnija. Površina se zato slaže iz svih verzija objavljene prijave:
//
//   - verzija kaže koju je zamijenila (Supersedes), pa se usporedbom s njom
//     zna što je osoba promijenila, a što je samo prepisano;
//   - za urudžbu i za rješenje posebno vrijedi zadnja verzija koja ih je
//     promijenila. Promjena je i ispravljena klasa i ponovno otvorena prijava,
//     pa ih starija izmjena s drugog računala ne vraća;
//   - urudžba se ne slaže iz dvije: klasa jedne i broj druge osobe ne bi
//     odgovarali bilješci na PDF-u, a on je s urudžbom upisan zajedno; kad
//     se isti nacrt objavi na dva računala, na površinu ide PDF uz važeću
//     urudžbu umjesto kasnijeg PDF-a druge objave bez klase
//     (izvornikPrijaveNaPovrsini);
//   - ostalo je iz zadnje objavljene verzije. Nacrt spremljen na računalu do
//     kojeg objava još nije stigla ne vraća objavljenu prijavu u nacrt.
//
// Ishod ovisi samo o skupu verzija, a ne o redu kojim su stigle. Program
// starijeg izdanja i dalje pokazuje zadnju verziju.
//
// Prije izmjene na ovom računalu spojeno se stanje upiše u knjigu kad ga
// zadnja verzija nema (zapisSpajanja, PrijavaRepository.izmijeniObjavljenu).
// Bez toga se ponovno otvorena prijava ne bi razlikovala od one za čije se
// rješenje nije znalo.

// dioPrijave je dio objavljene prijave koji se mijenja zasebno
type dioPrijave struct {
	jednak  func(a, b *models.PrijavaSTerena) bool
	prepisi func(u, iz *models.PrijavaSTerena)
}

var (
	dioUrudzba = &dioPrijave{
		jednak: func(a, b *models.PrijavaSTerena) bool {
			return a.Klasa == b.Klasa && a.Urbroj == b.Urbroj && istiTrenutak(a.PrimljenoAt, b.PrimljenoAt)
		},
		prepisi: func(u, iz *models.PrijavaSTerena) {
			u.Klasa, u.Urbroj, u.PrimljenoAt = iz.Klasa, iz.Urbroj, iz.PrimljenoAt
		},
	}
	dioRjesenje = &dioPrijave{
		jednak: func(a, b *models.PrijavaSTerena) bool {
			return rijesenaPrijava(a) == rijesenaPrijava(b) && a.RijesioID == b.RijesioID && istiTrenutak(a.RijesenoAt, b.RijesenoAt)
		},
		prepisi: func(u, iz *models.PrijavaSTerena) {
			if rijesenaPrijava(u) != rijesenaPrijava(iz) {
				u.Status = iz.Status
			}
			u.RijesioID, u.Rijesio, u.RijesenoAt = iz.RijesioID, iz.Rijesio, iz.RijesenoAt
		},
	}
	dijeloviPrijave = []*dioPrijave{dioUrudzba, dioRjesenje}
)

// rijesenaPrijava javlja je li prijava riješena, i kad je stanje napisalo
// starije izdanje (prijavaArhivirana)
func rijesenaPrijava(p *models.PrijavaSTerena) bool {
	return p.Rijesena() || p.Status == prijavaArhivirana
}

func istiTrenutak(a, b *time.Time) bool {
	if a == nil || b == nil {
		return a == b
	}
	return a.Equal(*b)
}

// verzijaPrijave je verzija objavljene prijave s pročitanim sadržajem
type verzijaPrijave struct {
	ledger.Version
	prijava models.PrijavaSTerena
}

// prijavaNaPovrsini je verzija prijave koja stoji na površini, iz povijesti
// od najnovije prema najstarijoj: zadnja objavljena, s urudžbom i rješenjem
// kakve je tko zadnji upisao. Dok prijava nije objavljena, i kad je zadnja
// verzija brisanje ili se ne da pročitati, vrijedi zadnja verzija.
func prijavaNaPovrsini(povijest []ledger.Version) ledger.Version {
	var zadnja models.PrijavaSTerena
	if povijest[0].Archived || json.Unmarshal(povijest[0].Payload, &zadnja) != nil {
		return povijest[0]
	}
	if objavljene := objavljeneVerzije(povijest); len(objavljene) > 0 {
		return spojenaPrijava(objavljene)
	}
	return povijest[0]
}

// spojenaPrijava je zadnja objavljena verzija s dijelovima iz verzija koje su
// ih zadnje promijenile; kad je u njoj već sve, ostaje kakva jest
func spojenaPrijava(objavljene []verzijaPrijave) ledger.Version {
	osnova := objavljene[0]
	spojena, promijenjeno := osnova.prijava, false
	for _, d := range dijeloviPrijave {
		if iz := zadnjaIzmjena(objavljene, d); iz != nil && !d.jednak(&spojena, iz) {
			d.prepisi(&spojena, iz)
			promijenjeno = true
		}
	}
	if promijenjeno {
		osnova.Payload, _ = json.Marshal(spojena) // pročitano iz JSON-a, pa se da i zapisati
	}
	return osnova.Version
}

// objavljeneVerzije su žive verzije povijesti u kojima je prijava objavljena
func objavljeneVerzije(povijest []ledger.Version) []verzijaPrijave {
	var out []verzijaPrijave
	for _, v := range povijest {
		x := verzijaPrijave{Version: v}
		if !v.Archived && json.Unmarshal(v.Payload, &x.prijava) == nil && x.prijava.Objavljena() {
			out = append(out, x)
		}
	}
	return out
}

// zadnjaIzmjena je prijava iz zadnje verzije koja je dio d promijenila; nil
// kad ga nije promijenila nijedna
func zadnjaIzmjena(objavljene []verzijaPrijave, d *dioPrijave) *models.PrijavaSTerena {
	if v := zadnjaVerzijaIzmjene(objavljene, d); v != nil {
		return &v.prijava
	}
	return nil
}

// zadnjaVerzijaIzmjene je zadnja objavljena verzija koja je dio d promijenila;
// nil kad ga nije promijenila nijedna
func zadnjaVerzijaIzmjene(objavljene []verzijaPrijave, d *dioPrijave) *verzijaPrijave {
	for i := range objavljene {
		if promijenila(objavljene, i, d) {
			return &objavljene[i]
		}
	}
	return nil
}

// promijenila javlja je li i-ta verzija promijenila dio d prema verziji koju
// je zamijenila. Kad te verzije nema (nije stigla ili je sažeta) ili je nacrt,
// promjena je svaki upisani dio, a prazan ne kaže ništa. Zapis spajanja nije
// ničija izmjena; vrijedi samo za ono čega u starijim verzijama nema.
func promijenila(objavljene []verzijaPrijave, i int, d *dioPrijave) bool {
	v, starije := &objavljene[i], objavljene[i+1:]
	if zapisSpajanja(v, starije) {
		return !d.jednak(&v.prijava, &models.PrijavaSTerena{}) && !imaDio(starije, &v.prijava, d)
	}
	prije := &models.PrijavaSTerena{}
	for j := range objavljene {
		if objavljene[j].VersionID == v.Supersedes {
			prije = &objavljene[j].prijava
		}
	}
	return !d.jednak(&v.prijava, prije)
}

// zapisSpajanja javlja da je verzija samo spojeno stanje starijih, upisano
// prije izmjene: nosi vrijeme izmjene jedne od njih, a svaka izmjena svoje
func zapisSpajanja(v *verzijaPrijave, starije []verzijaPrijave) bool {
	for i := range starije {
		if starije[i].prijava.UpdatedAt.Equal(v.prijava.UpdatedAt) {
			return true
		}
	}
	return false
}

// imaDio javlja nosi li neka od verzija dio d kakav je na prijavi p
func imaDio(verzije []verzijaPrijave, p *models.PrijavaSTerena, d *dioPrijave) bool {
	for i := range verzije {
		if d.jednak(&verzije[i].prijava, p) {
			return true
		}
	}
	return false
}

// izvornikPrijaveNaPovrsini bira verziju PDF izvornika prijave za površinu iz
// povijesti izvornika i same prijave (od najnovije), tako da uz važeću urudžbu
// stoji njezin PDF umjesto kasnijeg PDF-a druge objave bez klase.
func izvornikPrijaveNaPovrsini(izvornici, prijave []ledger.Version) ledger.Version {
	zadnji := izvornici[0]
	if zadnji.Archived {
		return zadnji
	}
	ur, objavljene := vazecaUrudzba(prijave)
	if ur == nil {
		return zadnji
	}
	uzZadnji := prijavaUzIzvornik(zadnji, objavljene)
	if uzZadnji == nil || dioUrudzba.jednak(&uzZadnji.prijava, &ur.prijava) {
		return zadnji
	}
	if iz, ok := izvornikZaVerziju(izvornici, *ur); ok {
		return iz
	}
	return zadnji
}

// vazecaUrudzba vraća verziju prijave čija urudžba vrijedi na površini i sve
// objavljene verzije prijave; nil kad prijava nije živa ili nema urudžbu.
func vazecaUrudzba(prijave []ledger.Version) (*verzijaPrijave, []verzijaPrijave) {
	if len(prijave) == 0 || prijave[0].Archived {
		return nil, nil
	}
	objavljene := objavljeneVerzije(prijave)
	return zadnjaVerzijaIzmjene(objavljene, dioUrudzba), objavljene
}

// prijavaUzIzvornik nalazi objavljenu verziju prijave upisanu u istoj
// transakciji s izvornikom v, preskačući zapise spajanja bez vlastitog PDF-a.
func prijavaUzIzvornik(v ledger.Version, objavljene []verzijaPrijave) *verzijaPrijave {
	kad, ok := vrijemeIzvornika(v)
	if !ok {
		return nil
	}
	for i := range objavljene {
		p := &objavljene[i]
		if !zapisSpajanja(p, objavljene[i+1:]) && p.NodeID == v.NodeID && p.prijava.UpdatedAt.Equal(kad) {
			return p
		}
	}
	return nil
}

// izvornikZaVerziju nalazi živu verziju izvornika upisanu u istoj transakciji
// s verzijom prijave p.
func izvornikZaVerziju(izvornici []ledger.Version, p verzijaPrijave) (ledger.Version, bool) {
	for _, v := range izvornici {
		kad, ok := vrijemeIzvornika(v)
		if ok && v.NodeID == p.NodeID && kad.Equal(p.prijava.UpdatedAt) {
			return v, true
		}
	}
	return ledger.Version{}, false
}

// vrijemeIzvornika čita vrijeme izmjene žive verzije izvornika; false kad je
// verzija obrisana, nečitljiva ili bez vremena.
func vrijemeIzvornika(v ledger.Version) (time.Time, bool) {
	if v.Archived {
		return time.Time{}, false
	}
	var iz models.IzvornikLista
	if json.Unmarshal(v.Payload, &iz) != nil || iz.UpdatedAt.IsZero() {
		return time.Time{}, false
	}
	return iz.UpdatedAt, true
}
