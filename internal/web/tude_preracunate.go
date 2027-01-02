package web

import (
	"cmp"
	"context"
	"errors"
	"slices"
	"strings"
	"time"

	"gocop/internal/models"
	"gocop/internal/prognoza"
)

// Tuđa prognoza za obližnju letvu. Kad služba ne izdaje prognozu za našu letvu, a
// izdaje je za letvu točno nasuprot (prognoza.ParoviObala) ili malo uzvodno
// (uzvodneZaPrikaz), ta se prognoza pokazuje i na našoj, cijela pomaknuta za isti
// iznos: naš izmjereni vodostaj manje vodostaj koji služba uz to izdanje navodi
// za isti sat. Kad izravna prognoza postoji, ostaje samo ona.
//
// Preračun postoji samo na kartici i na grafu, uz ime letve za koju je prognoza
// izdana. U bazu se ne zapisuje, pa ne ulazi ni u naš račun, ni u arhivu, ni u
// usporedbe s tuđim prognozama.

// PreracunNajdalje je koliko naše mjerenje smije biti daleko od sata za koji
// služba navodi svoj vodostaj. Dalje od toga voda se već mogla promijeniti, pa
// preračuna nema.
const PreracunNajdalje = 3 * time.Hour

// uzvodneZaPrikaz su naše letve bez letve nasuprot i strana letva malo uzvodno
// čija se prognoza preračunava na njih. Popis služi samo prikazu. U
// prognoza.ParoviObala ove letve ne idu, jer se iz tog popisa popunjavaju i sati
// u računu naše prognoze, a ondje uzvodna letva ne zamjenjuje našu.
var uzvodneZaPrikaz = map[string]string{
	"dalj":    "bogojevo",    // Srbija
	"vrbovka": "szentborbas", // Mađarska
}

// letvaZaPreracun je letva čija se prognoza preračunava na zadanu: ona s druge
// obale, a kad je nema, obližnja uzvodna.
func letvaZaPreracun(letva string) (string, bool) {
	if druga, ima := prognoza.DrugaObala(letva); ima {
		return druga, true
	}
	uzvodna, ima := uzvodneZaPrikaz[letva]
	return uzvodna, ima
}

// dodajPreracunate dopunjuje prognoze jednog izvora (tude) našim letvama za koje
// ih on ne izdaje, a izdaje ih za obližnju (letvaZaPreracun). Zadana letva
// ograničava posao na nju; prazna znači sve. Grešku vraća samo kad se tuđa baza
// ne da pročitati.
func (h *PrognozeHandler) dodajPreracunate(ctx context.Context, c *CitacPrognoza, izdano time.Time, izvor string,
	tude map[string]map[int64]TudaVrijednost, postaje map[string]models.Station, letva string) error {
	var treba []string
	for _, nasa := range naseZaPreracun(postaje, letva) {
		if druga, _ := letvaZaPreracun(nasa); len(tude[nasa]) == 0 && len(tude[druga]) > 0 {
			treba = append(treba, nasa)
		}
	}
	if len(treba) == 0 {
		return nil
	}
	sidra, err := c.SidraTudih(izvor, izdano)
	if err != nil {
		return err
	}
	for _, nasa := range treba {
		druga, _ := letvaZaPreracun(nasa)
		sidro, ima := sidra[druga]
		if !ima {
			continue
		}
		if cm, ima := h.izmjerenoOko(ctx, postaje[nasa], sidro.Sat, c.mjerenjaDo(izdano)); ima {
			tude[nasa] = pomaknute(tude[druga], sidro, cm, cmp.Or(zaLetvu(imeLetve(postaje, druga)), druga))
		}
	}
	return nil
}

// naseZaPreracun su naše letve koje imaju letvu za preračun, po šifri; samo jedna
// kad je zadana. Strane letve nose državu u imenu i preračun ne dobivaju.
func naseZaPreracun(postaje map[string]models.Station, samo string) []string {
	var out []string
	for kod, st := range postaje {
		if samo != "" && samo != kod {
			continue
		}
		_, drzava := imeIDrzava(st.Name)
		if _, ima := letvaZaPreracun(kod); ima && drzava == "" {
			out = append(out, kod)
		}
	}
	slices.Sort(out)
	return out
}

// izmjerenoOko je izmjereni vodostaj letve najbliži zadanom satu, najviše
// PreracunNajdalje od njega i ne poslije do. Uzima se s izmjerene crte grafa:
// bez procjene, kote i kvara, a i bez očitanja u koje program sumnja. U satu s
// ručnim očitanjem vrijedi ono koje uzima i ostatak stranice
// (prednostUSatuSRucnim), pa ne i uređaj kojem ručno proturječi.
func (h *PrognozeHandler) izmjerenoOko(ctx context.Context, st models.Station, sat int64, do time.Time) (float64, bool) {
	if h.readings == nil {
		return 0, false
	}
	kad := satOdEpohe(sat)
	if kraj := kad.Add(PreracunNajdalje); kraj.Before(do) {
		do = kraj
	}
	rs, sud, err := h.ocitanjaISito(ctx, st, kad.Add(-PreracunNajdalje), do)
	if err != nil && !errors.Is(err, context.Canceled) {
		h.greske.zapisi(time.Now(), "preračunate prognoze", "prognoze: čitanje očitanja letve %s za preračun tuđe prognoze: %v", st.Code, err)
	}
	rs = slices.DeleteFunc(rs, func(rd models.Reading) bool { return !rd.VodostajURacunu() })
	rs = prosijano(prednostUSatuSRucnim(rs, sud), sud, izbacenoIliUKvaru)
	if err != nil || len(rs) == 0 {
		return 0, false
	}
	naj := rs[0]
	for _, rd := range rs[1:] {
		if imaPrednost(rd, naj, sat) {
			naj = rd
		}
	}
	return float64(*naj.LevelCm), true
}

// pomaknute su vrijednosti druge letve pomaknute tako da u satu sidra budu
// jednake izmjerenom cm. za je ime druge letve, koje stoji uz svaku vrijednost.
func pomaknute(druge map[int64]TudaVrijednost, sidro SidroTude, cm float64, za string) map[int64]TudaVrijednost {
	out := make(map[int64]TudaVrijednost, len(druge))
	for sat, v := range druge {
		// dok se čitalo, stiglo je novije izdanje: sidro nije od ovih vrijednosti
		if v.Izdano != sidro.Izdano {
			return nil
		}
		v.Cm += cm - sidro.Cm
		v.Za = za
		out[sat] = v
	}
	return out
}

// zaLetvu je ime strane letve bez države, u akuzativu: „Bačka Palanka (Srbija)”
// daje „Bačku Palanku”, za natpis „za Bačku Palanku, preračunato”.
func zaLetvu(naziv string) string {
	ime, _ := imeIDrzava(naziv)
	rijeci := strings.Fields(ime)
	for i, r := range rijeci {
		rijeci[i] = akuzativ(r)
	}
	return strings.Join(rijeci, " ")
}

// preracunato je oznaka uz prognozu izdanu za obližnju letvu; prazna kad je
// prognoza izdana baš za ovu letvu.
func preracunato(za string) string {
	if za == "" {
		return ""
	}
	return "za " + za + ", preračunato"
}

// NapomenaPreracunate je napomena kartice: „RS: za Bezdan, preračunato”.
type NapomenaPreracunate struct{ Oznaka, Klasa, Opis string }

// Preracunate su napomene kartice o preračunatim tuđim prognozama,
// po jedna za svaku službu. Na mobitelu se naslov uz vrijednost ne vidi, pa isto
// piše i ispod termina.
func (l LetvaPrognoze) Preracunate() []NapomenaPreracunate {
	var out []NapomenaPreracunate
	for _, d := range l.Dani {
		for _, t := range d.Tude {
			if n := (NapomenaPreracunate{t.Oznaka, t.Klasa, preracunato(t.Za)}); t.Za != "" && !slices.Contains(out, n) {
				out = append(out, n)
			}
		}
	}
	return out
}
