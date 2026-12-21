package prognoza

import (
	"cmp"
	"maps"
	"slices"
	"strings"
)

// UlogaLetve kaže što letva radi u modelu. Treba paketu za analizu
// (letve.csv), da onaj tko model provjerava zna koje letve i u kojoj
// veličini model čita. Slaže se samo čitanjem postavki modela.
type UlogaLetve struct {
	Velicina  string   // veličina satnog lanca (Velicine), prazno izvan lanca
	UPrognozi bool     // letvu čita prognoza (LetvaUlaziUPrognozu)
	Ulazi     []string // ulazi računa satnog lanca kojem je letva cilj
	Uloge     []string // npr. lanac-cilj, lanac-ulaz, dnevni-cilj
}

// velicinaPoUlozi je veličina letve izvan satnog lanca, po prvoj ulozi koju
// ima: razina akumulacije je u cm n.m., elektrane su u protoku, a dnevni
// model i prenesene letve čitaju vodostaj.
var velicinaPoUlozi = []struct{ uloga, velicina string }{
	{"prenesena-cilj", "vodostaj"},
	{"operater-razina", "kota"},
	{"operater-ulaz", "protok"},
	{"operater-cilj", "protok"},
	{"dnevni-ulaz", "vodostaj"},
	{"dnevni-cilj", "vodostaj"},
}

// VelicinaModela je veličina u kojoj model letvu čita.
func (u UlogaLetve) VelicinaModela() string {
	if u.Velicina != "" {
		return u.Velicina
	}
	for _, v := range velicinaPoUlozi {
		if slices.Contains(u.Uloge, v.uloga) {
			return v.velicina
		}
	}
	return ""
}

// UlogeLetava su uloge svih letava iz postavki modela, po šifri letve.
// Uloge letve stoje redom kojim ih model slaže, a karte se čitaju po
// poredanim ključevima, pa je popis svaki put isti.
func UlogeLetava() map[string]UlogaLetve {
	return slozeneUloge(izvoriUloga{odvojeni: OdvojeniRacuni, rezerve: Rezerve, dnevni: CiljeviDnevnog()})
}

// UlogeSaZapisima su uloge letava kako ih model računa uz retke modela
// (model_letve) iz b, istim funkcijama kojima model retke primjenjuje.
// Glavna letva s valjanim retkom čita ulaze i rezerve iz retka. Odvojeni
// računi su oni koje model računa: retci koji prođu provjeru i namješteni
// računi iz programa, s veličinom i rezervama iz zapisa. Dnevni model
// glavnih ciljeva uzima blokove iz zapisa, a ostale letve s dnevnim zapisom
// koji prođe provjeru dodaju se kao ciljevi. Uz uloge vraća letve čiji
// redak model ne uzima, s razlogom.
//
// Svaki račun dobiva okvir kakav mu daje model: glavni lanac samo Glavne,
// dnevni model i sektor, a odvojeni računi cijeli okvir. Glavne, promašaji
// računa iz programa i letve izdanja (UIzdanju, iz zadnjeg izdanja prije sata
// doSata) čitaju se iz b, kad ih okvir nema.
func UlogeSaZapisima(b Citac, o OkvirModela, doSata int64) (map[string]UlogaLetve, map[string]error, error) {
	z, err := procitajZapiseUloga(b, o, doSata)
	if err != nil {
		return nil, nil, err
	}
	iz, odbijeni := z.izvori()
	return slozeneUloge(iz), odbijeni, nil
}

// zapisiUloga su retci modela pročitani za uloge, s okvirom provjere.
type zapisiUloga struct {
	svi, racuni                map[string]ZapisLetve
	pokvareni, pokvareniRacuni map[string]error
	o                          OkvirModela
}

func procitajZapiseUloga(b Citac, o OkvirModela, doSata int64) (zapisiUloga, error) {
	z := zapisiUloga{o: o}
	var err error
	if z.svi, z.pokvareni, err = ZapisiLetvi(b); err != nil {
		return z, err
	}
	if z.o.Glavne == nil {
		if z.o.Glavne, err = SveInacice(b); err != nil {
			return z, err
		}
	}
	return z, z.citajRacune(b, doSata)
}

// citajRacune čita zapise satnih računa s promašajima, kao dodatni krug
// izdanja, i letve koje izdanje računa glavnim računom, kad nisu zadane.
func (z *zapisiUloga) citajRacune(b Citac, doSata int64) error {
	promasaji, err := Promasaji(b)
	if err != nil {
		return err
	}
	if z.racuni, z.pokvareniRacuni, err = zapisiZaRacun(b, promasaji); err != nil || z.o.UIzdanju != nil {
		return err
	}
	z.o.UIzdanju, err = letveIzdanja(b, doSata, z.racuni)
	return err
}

// letveIzdanja su letve koje zadnje izdanje prije sata doSata već računa
// glavnim računom (OkvirModela.UIzdanju), koliko se to iz baze vidi: letve s
// dnevnim retcima, letve prognoze unatrag i letve sa satnim retcima koje
// nemaju satnog zapisa. Retke glavnog i odvojenog računa baza ne razlikuje, a
// satni retci letve sa satnim zapisom obično su od odvojenog računa. Letve
// koje glavni račun nije mogao izračunati baza ne pamti; to su letve lanca,
// koje su ionako zauzete.
func letveIzdanja(b Citac, doSata int64, racuni map[string]ZapisLetve) (map[string]bool, error) {
	r, err := b.Query(`WITH zadnje AS (SELECT max(izdano) i FROM izdanja WHERE izdano < ?)
		SELECT letva, 1 FROM dnevne WHERE izdano = (SELECT i FROM zadnje)
		UNION SELECT letva, 0 FROM izdane WHERE izdano = (SELECT i FROM zadnje)`, doSata)
	if err != nil {
		return nil, err
	}
	defer r.Close()
	out := map[string]bool{}
	for r.Next() {
		var letva string
		var dnevna bool
		if err := r.Scan(&letva, &dnevna); err != nil {
			return nil, err
		}
		if _, satni := racuni[letva]; dnevna || !satni || slices.ContainsFunc(UnatragLetve, func(u LetvaUnatrag) bool { return u.Letva == letva }) {
			out[letva] = true
		}
	}
	return out, r.Err()
}

// izvori primjenjuju retke kao model: glavni lanac, odvojeni računi, dnevni
// model. Uz izvore vraća retke koje model ne uzima.
func (z zapisiUloga) izvori() (izvoriUloga, map[string]error) {
	iz := izvoriUloga{glavni: map[string][]string{}, rezerve: map[string][][]string{}, velicine: map[string]string{}}
	maps.Copy(iz.rezerve, Rezerve)
	glavni, odbijeniGlavni := glavniIzZapisa(z.svi, z.pokvareni, OkvirModela{Glavne: z.o.Glavne}) // kao zapisiZaNamjestanje
	iz.uzmiGlavne(glavni)
	isk := ProvjeriZapise(z.racuni, z.pokvareniRacuni, z.o)
	iz.uzmiOdvojene(ostaliZapisi(z.racuni, isk))
	postava, odbijeniDnevni := postavaIzZapisa(z.svi)
	ciljevi, bezDnevnog := dnevniCiljeviIzZapisa(z.svi, OkvirModela{Glavne: z.o.Glavne, ImaSektor: z.o.ImaSektor}) // kao dnevniKrugZapisa
	iz.dnevni = slices.Concat(ciljeviDnevnogIz(postava), ciljevi)
	return iz, z.odbijeni(odbijeniGlavni, isk, odbijeniDnevni, bezDnevnog)
}

// odbijeni su razlozi samo za retke iz baze; namješteni računi iz programa
// koje model ne računa nisu retci.
func (z zapisiUloga) odbijeni(razlozi ...map[string]error) map[string]error {
	out := map[string]error{}
	for _, r := range razlozi {
		for l, razlog := range r {
			if _, ima := z.svi[l]; ima || z.pokvareni[l] != nil {
				out[l] = razlog
			}
		}
	}
	return out
}

// izvoriUloga su računi iz kojih se slažu uloge: iz programa, ili iz
// programa s retcima modela.
type izvoriUloga struct {
	glavni   map[string][]string   // ulazi letava glavnog lanca s valjanim retkom
	odvojeni []Racun               // odvojeni računi
	rezerve  map[string][][]string // rezerve računa po letvi
	velicine map[string]string     // veličina iz retka, ispred one iz programa
	dnevni   []DnevniCilj          // ciljevi dnevnog modela
}

// uzmiGlavne: glavna letva s valjanim retkom računa iz ulaza i rezervi retka.
func (iz *izvoriUloga) uzmiGlavne(glavni map[string]ZapisLetve) {
	for l, z := range glavni {
		iz.glavni[l] = bezRazmaka(z.Racun.Ulazi)
		iz.rezerve[l] = z.Racun.Rezerve
	}
}

// uzmiOdvojene: odvojeni računi su samo oni koje model računa, redom šifri,
// s rezervama iz zapisa.
func (iz *izvoriUloga) uzmiOdvojene(dobri map[string]ZapisLetve) {
	for _, l := range slices.Sorted(maps.Keys(dobri)) {
		z := dobri[l]
		iz.odvojeni = append(iz.odvojeni, Racun{Letva: z.Letva, Ulazi: bezRazmaka(z.Racun.Ulazi)})
		iz.rezerve[l] = z.Racun.Rezerve
		iz.velicine[l] = z.Velicina
	}
}

// bezRazmaka su zapisi letava bez razmaka oko šifre.
func bezRazmaka(zapisi []string) []string {
	out := make([]string, 0, len(zapisi))
	for _, z := range zapisi {
		out = append(out, strings.TrimSpace(z))
	}
	return out
}

func slozeneUloge(iz izvoriUloga) map[string]UlogaLetve {
	u := &ulogeLetava{uloge: map[string][]string{}, ulazi: map[string][]string{}}
	u.lanac(iz)
	u.dnevni(iz.dnevni)
	u.ugadjanje()
	u.zamjene()
	u.pricuvni()
	u.ostalo()
	sluzbene := letvePrognoze()
	out := make(map[string]UlogaLetve, len(u.uloge))
	for l, uloge := range u.uloge {
		out[l] = UlogaLetve{Velicina: cmp.Or(iz.velicine[l], Velicine[l]), UPrognozi: sluzbene[l], Ulazi: u.ulazi[l], Uloge: uloge}
	}
	return out
}

type ulogeLetava struct {
	uloge map[string][]string
	ulazi map[string][]string
}

// dodaj upiše ulogu letvama. Mađarska prognoza nije letva, a prazno mjesto
// (operater bez letve razine) preskače se.
func (u *ulogeLetava) dodaj(uloga string, letve ...string) {
	for _, l := range letve {
		if l == "" || strings.HasPrefix(l, Madjarska) {
			continue
		}
		l = sifraLetve(l)
		if !slices.Contains(u.uloge[l], uloga) {
			u.uloge[l] = append(u.uloge[l], uloga)
		}
	}
}

func (u *ulogeLetava) racun(cilj, ulaz string, r Racun) {
	u.dodaj(cilj, r.Letva)
	u.dodaj(ulaz, r.Ulazi...)
	u.ulazi[sifraLetve(r.Letva)] = slices.Clone(r.Ulazi) // kopija: izmjena ne smije dirati račun modela
}

// racunLanca je račun satnog lanca s ulazima iz zapisa glavne letve, kad ga
// ima. Račun je kopija, pa Tokovi ostaju kakvi jesu.
func (iz izvoriUloga) racunLanca(r Racun) Racun {
	if ulazi, ima := iz.glavni[sifraLetve(r.Letva)]; ima {
		r.Ulazi = ulazi
	}
	return r
}

// lanac: računi satnog lanca, odvojeni računi i rezerve.
func (u *ulogeLetava) lanac(iz izvoriUloga) {
	for _, t := range Tokovi {
		for _, r := range t.Racuni {
			u.racun("lanac-cilj", "lanac-ulaz", iz.racunLanca(r))
		}
	}
	for _, r := range iz.odvojeni {
		u.racun("odvojeni-cilj", "odvojeni-ulaz", r)
	}
	for _, l := range slices.Sorted(maps.Keys(iz.rezerve)) {
		for _, ulazi := range iz.rezerve[l] {
			u.dodaj("lanac-rezerva-ulaz("+l+")", ulazi...)
		}
	}
}

// dnevni: ciljevi i ulazi dnevnog modela, s rezervama.
func (u *ulogeLetava) dnevni(ciljevi []DnevniCilj) {
	for _, c := range ciljevi {
		u.dodaj("dnevni-cilj", c.Letva)
		for _, in := range c.Inacice() {
			u.dodaj("dnevni-ulaz", in.Ulazi...)
		}
	}
	u.dodaj("dnevni-rezerva-budimpeste", RezerveBudimpeste...)
	for _, l := range slices.Sorted(maps.Keys(DnevneRezerve)) {
		for _, ulazi := range DnevneRezerve[l] {
			u.dodaj("dnevni-ulaz", ulazi...)
		}
	}
}

// ugadjanje: čvorovi i letve koje dnevni model ugađa, i vrhovi iz dnevnog.
func (u *ulogeLetava) ugadjanje() {
	u.dodaj("ugadjanje-cvor", slices.Sorted(maps.Keys(UgadjanjeCvorova))...)
	u.dodaj("ugadjanje-letva", UgadjanjeLetve...)
	u.dodaj("vrh-iz-dnevnog", slices.Sorted(maps.Keys(VrhoviIzDnevnog))...)
}

// zamjene: rekonstrukcije rupa, parovi obala i zamjene ulaza.
func (u *ulogeLetava) zamjene() {
	for _, l := range slices.Sorted(maps.Keys(Rekonstrukcije)) {
		u.dodaj("rekonstrukcija-cilj", l)
		for _, s := range Rekonstrukcije[l] {
			u.dodaj("rekonstrukcija-susjed", s.Letva)
		}
	}
	for _, p := range ParoviObala {
		u.dodaj("par-obala", p[0], p[1])
	}
	for _, l := range slices.Sorted(maps.Keys(ZamjeneUlaza)) {
		u.dodaj("zamjena-ulaza-cilj", l)
		for _, n := range ZamjeneUlaza[l].Nacini {
			for _, d := range n {
				u.dodaj("zamjena-ulaza-dio", d.Letva)
			}
		}
	}
}

// pricuvni: pričuvni putovi, bez mađarske prognoze.
func (u *ulogeLetava) pricuvni() {
	for _, p := range PricuvniPutovi {
		u.dodaj("pricuvni-cilj", p.Letva)
		for _, put := range p.Putovi {
			u.dodaj("pricuvni-ulaz", put...)
		}
	}
}

// ostalo: prenesene letve i elektrane s modelom ispuštanja.
func (u *ulogeLetava) ostalo() {
	for _, p := range PreneseneLetve {
		u.dodaj("prenesena-cilj", p.Letva)
		u.dodaj("prenesena-izvor", p.Izvori...)
	}
	for _, o := range Operateri {
		u.dodaj("operater-cilj", o.Letva)
		u.dodaj("operater-razina", o.Razina)
		u.dodaj("operater-ulaz", o.Ulazi...)
	}
}
