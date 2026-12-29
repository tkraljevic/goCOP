package models

import (
	"errors"
	"fmt"
	"math"
	"slices"
	"strconv"
	"strings"
)

// Vodostaj na akumulaciji i retenciji (Odluke (28. 12. 2026.)). Čuvar javi
// centimetre na letvi ili kotu vode u m n. J. m., a program prima oboje.
//
// U knjigu ide broj kakav je upisan, imala letva kotu nule ili ne: vodostaj u
// cm, a kota kao kota u cm (112,50 m je 11250) s jedinicom „m”. Isto vrijedi
// za pragove. Program taj broj nikad ne mijenja. Vodostaj na letvi izvede se
// iz njega po koti nule u Trstu: očitanjima na površini (tablica readings), a
// pragovima pri čitanju. Zato se poslije upisane, ispravljene ili maknute nule
// promijeni samo izvedeni vodostaj. Dok letva nule nema, i on je kota.
//
// Kroz program očitanje putuje kako stoji na površini: LevelCm je vodostaj na
// letvi, pa raspon, stadij i usporedba s mjernim uređajem rade u cm, a KotaCm
// uz njega je upisana kota. NaPovrsinu i ZaKnjigu prelaze iz jednog u drugo.
//
// Rasponi se ne preklapaju: vodostaj ide do 3000 cm, a kota od 5000 cm
// (RasponVodostaja). Prag od 5000 cm naviše zato je uvijek kota, a očitanje
// samo kad je upisano u m n. J. m. (Reading.Jedinica): mjerni uređaj u kvaru
// zna poslati i takav broj, a on ne smije postati uvjerljiv vodostaj.
//
// Letve akumulacija HEP-a (Station.KotaNM) ovdje ne ulaze: one kotu vode
// uvijek i ne preračunava se.

// Jedinica u kojoj je vodostaj upisan (Reading.Jedinica)
const (
	JedinicaCm = "cm"
	JedinicaM  = "m"
)

// JedinicaKote je natpis uz kotu vode
const JedinicaKote = "m n. J. m."

// JeKota javlja je li broj u cm kota vode, a ne vodostaj na letvi.
func JeKota(cm int) bool { return cm >= KotaNajmanjeCm && cm <= KotaNajviseCm }

// KotaTekst piše kotu zadanu u cm kao metre: 11250 je „112,50 m n. J. m.”.
func KotaTekst(cm int) string {
	return strings.Replace(strconv.FormatFloat(float64(cm)/100, 'f', 2, 64), ".", ",", 1) + " " + JedinicaKote
}

// upisanaNulaTrst je kota nule upisana u Trstu, i kad je 0
func (s Station) upisanaNulaTrst() (float64, bool) {
	sustav := strings.TrimSpace(s.ZeroDatumSystem)
	if s.ZeroDatum == nil || s.JeAkumulacija() || sustav != "" && !strings.EqualFold(sustav, ZeroDatumSystemOld) {
		return 0, false
	}
	return *s.ZeroDatum, true
}

// PrivremenaNula javlja da je kota nule u Trstu točno 0: letva na akumulaciji
// ili retenciji još nije ugrađena, pa nule zapravo nema.
func (s Station) PrivremenaNula() bool {
	kota, ima := s.upisanaNulaTrst()
	return ima && kota == 0
}

// NulaTrstCm je kota nule letve u Trstu u cm; netočno kad je nema ili je
// privremena. Samo se s njom preračunava kota u vodostaj: HVRS71 se od Trsta
// razlikuje, a kote na akumulacijama vode se u Trstu.
func (s Station) NulaTrstCm() (int, bool) {
	kota, ima := s.upisanaNulaTrst()
	return int(math.Round(kota * 100)), ima && kota != 0
}

// UpisujeKotu javlja smije li se na letvi upisati kota vode: označena je kao
// akumulacija ili retencija, ili kotu već vodi (privremena nula, prag upisan
// kao kota). Ostale letve bez kote nule primaju samo vodostaj u cm.
func (s Station) UpisujeKotu() bool {
	return !s.KotaNM && !s.JeAkumulacija() && (s.AkumulacijaRetencija || s.PrivremenaNula() || s.imaPragKotu())
}

// VodiKotuBezNule javlja da letva kotu vodi, a kote nule u Trstu nema: njezin
// se vodostaj tada pokazuje kao kota i po njoj se računa stadij.
func (s Station) VodiKotuBezNule() bool {
	_, ima := s.NulaTrstCm()
	return !ima && s.UpisujeKotu()
}

// CitaSeSUredjaja javlja preuzima li se vodostaj letve s mjernog uređaja.
func (s Station) CitaSeSUredjaja() bool { return s.JavniUvoz || s.TelemetrijaUvoz }

// JediniceUpisa su jedinice u kojima se na letvi upisuje vodostaj. Letva koja
// kotu smije primiti nudi obje kad ima kotu nule. Bez nule prima samo kotu, a
// kad joj mjerni uređaj šalje cm od svoje nule, samo cm: u istom nizu ne
// smiju stajati jedno i drugo.
func (s Station) JediniceUpisa() []string {
	if !s.UpisujeKotu() {
		return []string{JedinicaCm}
	}
	_, nula := s.NulaTrstCm()
	switch {
	case nula:
		return []string{JedinicaCm, JedinicaM}
	case s.CitaSeSUredjaja():
		return []string{JedinicaCm}
	}
	return []string{JedinicaM}
}

// NapomenaJedinice kaže uz polje vodostaja zašto letva koja smije primiti
// kotu nudi samo jednu jedinicu; prazno kad nudi obje ili kotu ne prima.
func (s Station) NapomenaJedinice() string {
	if _, nula := s.NulaTrstCm(); nula || !s.UpisujeKotu() {
		return ""
	}
	zasto := "Letva nema kotu nule."
	if s.ZeroDatumNew != nil {
		zasto = "Letva ima kotu nule samo u " + sustavIliHVRS(s.ZeroDatumNewSystem) + "."
	}
	if s.CitaSeSUredjaja() {
		return zasto + " Da možeš upisivati i kotu vode, uz letvu upiši kotu nule u Trstu."
	}
	return zasto + " Da možeš upisivati i centimetre na letvi, uz letvu upiši kotu nule u Trstu."
}

func sustavIliHVRS(sustav string) string {
	if sustav == "" {
		return ZeroDatumSystemNew
	}
	return sustav
}

// NaLetvu preračuna broj iz knjige u vodostaj na letvi: kotu umanji za kotu
// nule u Trstu. Kota ostaje kota dok letva nule nema, a i kad bi vodostaj po
// njoj bio nemoguć, jer je tada kriva nula, a ne kota. Vodostaj ostaje kakav
// jest.
func (s Station) NaLetvu(cm int) int {
	nula, ima := s.NulaTrstCm()
	if !ima || s.KotaNM || !JeKota(cm) || !VodostajURasponu(float64(cm-nula), false) {
		return cm
	}
	return cm - nula
}

// DrugaJedinica je isti vodostaj u drugoj jedinici, za redak ispod polja:
// „= 412 cm na letvi” uz kotu, „= 112,50 m n. J. m.” uz centimetre. Prazno
// bez kote nule u Trstu.
func (s Station) DrugaJedinica(cm int, jedinica string) string {
	nula, ima := s.NulaTrstCm()
	switch {
	case !ima:
		return ""
	case jedinica == JedinicaM:
		return "= " + cijeliHR(s.NaLetvu(cm)) + " cm na letvi"
	}
	return "= " + KotaTekst(cm+nula)
}

// UMetrima je vodostaj kao kota vode u metrima, za polje obrasca („112,50”);
// netočno kad letva nema kotu nule u Trstu, a broj nije kota.
func (s Station) UMetrima(cm int) (string, bool) {
	nula, ima := s.NulaTrstCm()
	switch {
	case JeKota(cm):
		return metri(cm), true
	case !ima:
		return "", false
	}
	return metri(cm + nula), true
}

// imaPragKotu javlja je li ijedan prag obrane u knjizi upisan kao kota
func (s Station) imaPragKotu() bool {
	return slices.ContainsFunc([]Threshold{s.Prep, s.Regular, s.Emergency, s.State}, func(t Threshold) bool {
		cm := t.UKnjizi()
		return cm != nil && JeKota(*cm)
	})
}

// UsporediviPragovi je letva bez pragova (i najvišeg zabilježenog) koji su u
// drugoj vrsti broja nego vodostaj: kota se ne uspoređuje s centimetrima na
// letvi.
func (s Station) UsporediviPragovi(vodostajCm int) Station {
	if s.KotaNM {
		return s
	}
	for _, t := range []*Threshold{&s.Prep, &s.Regular, &s.Emergency, &s.State, &s.Record} {
		if t.Cm != nil && JeKota(*t.Cm) != JeKota(vodostajCm) {
			t.Cm = nil
		}
	}
	return s
}

// PreracunajPragove preračuna u centimetre na letvi pragove koji su u knjizi
// upisani kao kota. Zove se jednom, nakon čitanja letve iz baze; UKnjizi i
// dalje vraća upisani broj.
func (s *Station) PreracunajPragove() {
	for _, t := range []*Threshold{&s.Prep, &s.Regular, &s.Emergency, &s.State, &s.Record} {
		if t.Cm == nil {
			continue
		}
		upisano := *t.Cm
		if naLetvi := s.NaLetvu(upisano); naLetvi != upisano {
			t.Cm, t.kota = &naLetvi, &upisano
		}
	}
}

// UKnjizi je broj praga kakav je upisan i kakav ide u knjigu: kota u cm kad
// je prag upisan kao kota, i kad je Cm već preračunat na letvu.
func (t Threshold) UKnjizi() *int {
	if t.kota != nil {
		return t.kota
	}
	return t.Cm
}

// ZaPolje je prag kako stoji u polju obrasca, onakav kakav je upisan: „+350”,
// kota kao „112,50”, a bez broja izvorni zapis.
func (t Threshold) ZaPolje() string {
	cm := t.UKnjizi()
	switch {
	case cm == nil:
		return t.Raw
	case JeKota(*cm):
		return metri(*cm)
	}
	return fmt.Sprintf("%+d", *cm)
}

// PragUKoti javlja smije li prag letve biti kota vode
func (s Station) PragUKoti() bool {
	return s.KotaNM || s.JeAkumulacija() || s.UpisujeKotu() && slices.Contains(s.JediniceUpisa(), JedinicaM)
}

// PragIzUnosa provjeri broj upisan u polje praga i vrati ga za knjigu: cm na
// letvi ili kotu u cm, kako je upisan. uMetrima znači da je upisan s
// decimalama ili s oznakom metara. Kota smije stajati samo na letvi koja je i
// za vodostaj prima, inače se s vodostajem ne da usporediti.
func (s Station) PragIzUnosa(v float64, uMetrima bool) (int, error) {
	cm := int(math.Round(v))
	if uMetrima {
		cm = int(math.Round(v * 100))
	}
	switch {
	case s.KotaNM || s.JeAkumulacija():
		return cm, nil
	case !s.PragUKoti():
		return cm, s.pragNijeKota(cm, uMetrima)
	case uMetrima:
		return s.pragIzKote(cm)
	}
	return s.pragIzCm(cm)
}

// pragIzKote je prag upisan u metrima na letvi koja kotu prima: kota u cm. Uz
// kotu nule vodostaj po njoj mora biti moguć.
func (s Station) pragIzKote(kota int) (int, error) {
	if !JeKota(kota) {
		return 0, errors.New("a kota vode je od 50 do 400 m")
	}
	nula, ima := s.NulaTrstCm()
	if !ima {
		return kota, nil
	}
	if cm := kota - nula; !VodostajURasponu(float64(cm), false) {
		return 0, fmt.Errorf("a to bi bilo %s cm na letvi, što nije moguće. Provjeri broj i kotu nule letve (%s)", cijeliHR(cm), KotaTekst(nula))
	}
	return kota, nil
}

// pragIzCm je prag upisan kao cijeli broj na letvi koja kotu prima. Uz kotu
// nule to su centimetri na letvi, a bez nje mora biti kota u cm.
func (s Station) pragIzCm(cm int) (int, error) {
	_, imaNulu := s.NulaTrstCm()
	switch {
	case imaNulu && JeKota(cm):
		return 0, errors.New("a to izgleda kao kota vode. Kotu upiši u metrima, npr. " + metri(cm))
	case !imaNulu && !JeKota(cm):
		return 0, errors.New("a letva nema kotu nule, pa se prag upisuje kao kota vode u " + JedinicaKote + ", npr. " + s.primjerKote())
	}
	return cm, nil
}

// pragNijeKota je greška za prag upisan kao kota na letvi koja je ne prima
func (s Station) pragNijeKota(cm int, uMetrima bool) error {
	const uCm = "upiši prag u centimetrima na letvi, npr. 350"
	switch {
	case !JeKota(cm) && uMetrima:
		return errors.New("a prag je cijeli broj centimetara na letvi, npr. 350")
	case !JeKota(cm):
		return nil
	case s.UpisujeKotu():
		return errors.New("a to je kota vode. Letva nema kotu nule u Trstu, a uređaj šalje centimetre: " + uCm)
	}
	sto := "a to su metri nad morem"
	if !uMetrima {
		sto = "a to izgleda kao kota vode"
	}
	return errors.New(sto + ". Prag se uspoređuje s vodostajem na letvi, pa po koti nema stadija obrane: " + uCm +
		". Kotu prima samo letva s uključenom kvačicom „Akumulacija ili retencija”")
}

// JeKota javlja je li vodostaj očitanja kota vode: letva nema kotu nule u
// Trstu, pa se nije dao preračunati u centimetre.
func (r Reading) JeKota() bool {
	return r.KotaCm != nil && r.LevelCm != nil && *r.KotaCm == *r.LevelCm
}

// ZaKnjigu je očitanje s vodostajem kakav je upisan: na površini može stajati
// već preračunat, a u knjigu ide samo ono što je upisano.
func (r Reading) ZaKnjigu() *Reading {
	if r.KotaCm != nil {
		r.LevelCm = r.KotaCm
	}
	return &r
}

// NaPovrsinu preračuna vodostaj upisan kao kota za letvu na kojoj očitanje
// stoji. LevelCm je broj iz knjige ili iz obrasca. Kad je uz njega već KotaCm
// iz koje je izveden, vodostaj nije mijenjan, pa upisana kota ostaje; inače je
// zamijenjen i stara kota više ne vrijedi, kao ni kad su odabrani centimetri.
// Jedinica „m” stoji samo uz kotu, pa uz broj u cm koji je zamijeni postaje
// „cm”. Broj u rasponu kote koji nije upisan u m n. J. m. ostaje kakav jest.
func (r *Reading) NaPovrsinu(st Station) {
	kota := r.KotaCm
	r.KotaCm, r.KotaVrijedi = nil, false
	if r.LevelCm == nil || st.KotaNM || r.Jedinica == JedinicaCm {
		return
	}
	if kota != nil && st.NaLetvu(*kota) == *r.LevelCm {
		r.Jedinica = JedinicaM // izmjena koja jedinicu ne zna ne smije je izbrisati
	} else {
		kota = r.LevelCm
	}
	switch {
	case r.Jedinica != JedinicaM:
		return
	case !JeKota(*kota):
		r.Jedinica = JedinicaCm
		return
	}
	upisano := *kota
	cm := st.NaLetvu(upisano)
	r.KotaCm, r.LevelCm = &upisano, &cm
	r.KotaVrijedi = cm == upisano && st.VodiKotuBezNule()
}

// NaPovrsinu2 je NaPovrsinu za drugi vodostaj objekta, na letvi st.
func (r *Reading) NaPovrsinu2(st Station) {
	drugi := Reading{LevelCm: r.Level2Cm, KotaCm: r.Kota2Cm, Jedinica: r.Jedinica2}
	drugi.NaPovrsinu(st)
	r.Level2Cm, r.Kota2Cm, r.Jedinica2 = drugi.LevelCm, drugi.KotaCm, drugi.Jedinica
}

// ZaKnjigu je letva s pragovima kakvi su upisani, bez preračuna.
func (s Station) ZaKnjigu() Station {
	for _, t := range []*Threshold{&s.Prep, &s.Regular, &s.Emergency, &s.State, &s.Record} {
		t.Cm, t.kota = t.UKnjizi(), nil
	}
	return s
}

// VodostajTekst je vodostaj očitanja s jedinicom: „412 cm” ili, kad je kota,
// „112,50 m n. J. m.”; prazno bez vodostaja.
func (r Reading) VodostajTekst() string {
	switch {
	case r.LevelCm == nil:
		return ""
	case r.JeKota():
		return KotaTekst(*r.LevelCm)
	}
	return strconv.Itoa(*r.LevelCm) + " cm"
}

// KotaVode je kota vode u metrima za očitanje koje je kota; nil za vodostaj u
// cm na letvi.
func (r Reading) KotaVode() *float64 {
	if !r.JeKota() {
		return nil
	}
	m := float64(*r.LevelCm) / 100
	return &m
}

// Vodostaj2Tekst je drugi vodostaj objekta, pisan kao VodostajTekst.
func (r Reading) Vodostaj2Tekst() string {
	switch {
	case r.Level2Cm == nil:
		return ""
	case r.Jedinica2 == JedinicaM && JeKota(*r.Level2Cm):
		return KotaTekst(*r.Level2Cm)
	}
	return strconv.Itoa(*r.Level2Cm) + " cm"
}

// VodostajIliKota piše vodostaj s jedinicom ondje gdje uz broj nema očitanja:
// broj u rasponu kote je kota vode.
func VodostajIliKota(cm int) string {
	if JeKota(cm) {
		return KotaTekst(cm)
	}
	return strconv.Itoa(cm) + " cm"
}

// VodostajSPredznakom piše vodostaj s predznakom, kako se piše uz pragove:
// „+412 cm”; kota se piše u metrima.
func VodostajSPredznakom(cm int, kota bool) string {
	if kota {
		return KotaTekst(cm)
	}
	return fmt.Sprintf("%+d cm", cm)
}

// RazinaIzUnosa provjeri upisani broj i vrati ga za knjigu: cm na letvi, a uz
// m n. J. m. kotu u cm, imala letva kotu nule ili ne. Vodostaj na letvi iz kote
// izvede Reading.NaPovrsinu. decimala je koliko je decimala napisano.
// Broj koji ne odgovara odabranoj jedinici ne mijenja se, nego vraća grešku s
// uputom: „112,50” uz cm i „230” uz m n. J. m. najčešće znače da jedinica
// nije odabrana.
func (s Station) RazinaIzUnosa(v float64, decimala int, jedinica string) (int, error) {
	switch {
	case jedinica == JedinicaM:
		return s.kotaIzUnosa(v, decimala)
	case !slices.Contains(s.JediniceUpisa(), JedinicaCm):
		return 0, errors.New("na ovoj letvi vodostaj se upisuje kao kota u " + JedinicaKote + ", npr. " + s.primjerKote() + ". " + s.NapomenaJedinice())
	}
	return s.CmIzUnosa(v, decimala)
}

// primjerKote je kota za primjer u poruci: prag pripreme upisan kao kota, a
// bez njega bilo koja
func (s Station) primjerKote() string {
	if cm := s.Prep.UKnjizi(); cm != nil && JeKota(*cm) {
		return metri(*cm)
	}
	return "112,50"
}

// CmIzUnosa je RazinaIzUnosa za centimetre na letvi. Zove se izravno samo za
// ispravak očitanja koje je već upisano u cm, a letva danas prima samo kotu.
func (s Station) CmIzUnosa(v float64, decimala int) (int, error) {
	cm := int(math.Round(v))
	upisano := upisanBroj(v, decimala)
	switch {
	case decimala > 0 && JeKota(int(math.Round(v*100))):
		return 0, errors.New(upisano + " cm izgleda kao kota vode. " + s.uputaZaKotu(int(math.Round(v*100))))
	case v != math.Trunc(v):
		return 0, errors.New("vodostaj u cm upisuje se bez decimala, a upisano je " + upisano + ".")
	case JeKota(cm):
		return 0, errors.New(upisano + " cm izgleda kao kota vode. " + s.uputaZaKotu(cm))
	}
	return cm, nil
}

// uputaZaKotu kaže što napraviti s kotom upisanom kao cm
func (s Station) uputaZaKotu(cm int) string {
	if slices.Contains(s.JediniceUpisa(), JedinicaM) {
		return "Ako je to kota, odaberi " + JedinicaKote + " i upiši " + metri(cm) + ". Ako su centimetri na letvi, ispravi broj."
	}
	return "Na ovoj letvi upisuju se samo centimetri na letvi, bez decimala, jer nema kotu nule u Trstu."
}

func (s Station) kotaIzUnosa(v float64, decimala int) (int, error) {
	kota := int(math.Round(v * 100))
	upisano := upisanBroj(v, decimala)
	switch {
	case !s.UpisujeKotu():
		return 0, errors.New("na ovoj letvi vodostaj se upisuje u cm. Kotu prima samo letva s uključenom kvačicom „Akumulacija ili retencija”.")
	case !slices.Contains(s.JediniceUpisa(), JedinicaM):
		return 0, errors.New("na ovoj letvi vodostaj se upisuje u cm. " + s.NapomenaJedinice())
	case !JeKota(kota):
		return 0, errors.New(strings.TrimSpace("kota " + upisano + " " + JedinicaKote + " je izvan raspona: program prima od 50 do 400 m. " + s.uputaZaCm("Provjeri broj.")))
	case decimala == 0:
		return 0, errors.New("upisano je " + upisano + " bez decimala. Ako je to kota vode, upiši " + metri(kota) + ". " + s.uputaZaCm(""))
	case decimala > 2:
		return 0, errors.New("kota vode upisuje se s najviše dvije decimale, npr. " + metri(kota) + ".")
	}
	nula, ima := s.NulaTrstCm()
	if !ima {
		return kota, nil
	}
	if cm := kota - nula; !VodostajURasponu(float64(cm), false) {
		return 0, fmt.Errorf("kota %s bila bi %s cm na letvi, a to nije moguće. Provjeri broj i kotu nule letve (%s)",
			KotaTekst(kota), cijeliHR(cm), KotaTekst(nula))
	}
	return kota, nil
}

// uputaZaCm kaže što kad su upisani centimetri; na letvi koja cm ne prima
// vraća inace
func (s Station) uputaZaCm(inace string) string {
	if !slices.Contains(s.JediniceUpisa(), JedinicaCm) {
		return inace
	}
	return "Ako su to centimetri, odaberi „cm na letvi”."
}

// upisanBroj piše broj s onoliko decimala koliko ih je upisano
func upisanBroj(v float64, decimala int) string {
	return strings.NewReplacer(".", ",", "-", "−").Replace(strconv.FormatFloat(v, 'f', decimala, 64))
}

// metri piše broj u cm kao metre na dvije decimale
func metri(cm int) string { return strings.TrimSuffix(KotaTekst(cm), " "+JedinicaKote) }

// VrijednostiIzvanRaspona je provjera raspona očitanja ove letve. Letva koja
// smije primiti kotu prima i broj u rasponu kote; svim ostalima gornja je
// granica 3000 cm.
func (s Station) VrijednostiIzvanRaspona(rd Reading) []IzvanRaspona {
	if rd.LevelCm != nil && s.UpisujeKotu() && JeKota(*rd.LevelCm) {
		rd.LevelCm = nil
	}
	return VrijednostiIzvanRaspona(rd, s.KotaNM)
}
