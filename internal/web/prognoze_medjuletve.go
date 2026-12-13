package web

import (
	"context"
	"time"

	"gocop/internal/models"
	"gocop/internal/prognoza"
)

// MedjuletveDunava su naše letve na Dunavu između letvi s ugađanjem, bez
// svojeg dnevnog modela (Odluke (22. 10. 2026.)). Satni lanac im ne vidi
// kišu, a susjedi uz satni lanac imaju i dnevni model, pa je uzdužni profil
// imao grbe: susjedi su rasli, a letve između nisu. Dnevni dio zato posuđuju
// od susjeda, po riječnom kilometru, i miješaju ga sa svojim satnim lancem
// istom težinom kao susjedi (prognoza.TezinaLanca). Dokle lanac letve seže
// (prognoza.DosegLanca: od Dunaföldvára do Iloka 144 sata, Esztergom 96),
// dalje stoji samo dnevni dio iz susjeda. Oznaka je p, kao na Dravi.
//
// Siga i Petreš leže između Batine i Aljmaša, iznad ušća Drave, a Aljmaš je
// ispod njega, pa njihov dio od Aljmaša nosi i nešto Drave; uspor uz ušće to
// djelomično opravdava. Nije posebno izmjereno. Srpsko Bogojevo (prognoza
// prenesena s Aljmaša i Dalja) leži između Aljmaša i Vukovara, pa ide isto
// kao Dalj; Bezdan, Apatin i Bačka Palanka imaju ugađanje izvora.
//
// Mađarske letve između Komároma, Budimpešte i Batine idu isto: Komárom i
// Budimpešta imaju ugađanje u lancu (prognoza.UgadjanjeCvorova), pa satni
// lanac letvi ispod njih već nosi kišu, a dnevni dio iz susjeda daje im i 5.
// i 6. dan. Nagybajcs je iznad Komároma i ostaje satni lanac.
var MedjuletveDunava = []LetvaIzSusjeda{
	{"esztergom", "komarom", "budapest"},
	{"dunafoldvar", "budapest", "batina"},
	{"paks", "budapest", "batina"},
	{"baja", "budapest", "batina"},
	{"dunaszekcso", "budapest", "batina"},
	{"mohacs", "budapest", "batina"},
	{"siga", "batina", "aljmas"},
	{"petres", "batina", "aljmas"},
	{"bogojevo", "aljmas", "vukovar"},
	{"dalj", "aljmas", "vukovar"},
	{"sotin", "vukovar", "ilok"},
	{"mohovo", "vukovar", "ilok"},
}

// letveSPosudbom su sve letve kojima vrijednost dolazi iz susjeda.
func letveSPosudbom() []LetvaIzSusjeda {
	return append(append([]LetvaIzSusjeda(nil), LetveIzSusjeda...), MedjuletveDunava...)
}

// dodajMedjuletve slaže nizove međuletava Dunava. Bez dnevne prognoze
// susjeda niz ostaje satni lanac.
func (u ulazPrikaza) dodajMedjuletve(po map[string]PregledLetve, out map[string]nizPrikaza) {
	for _, s := range MedjuletveDunava {
		l, imaX := po[s.Letva]
		w, imaW := tezinaSusjeda(u.postaje, s)
		p, imaP := u.polazisteMedjuletve(l)
		if !imaX || !imaW || !imaP || l.Nepovezana {
			continue
		}
		dp := dnevniIzSusjeda(w, p, u.dnevne[s.Uzvodna], u.dnevne[s.Nizvodna], u.izdanoH)
		out[s.Letva] = u.nizMedjuletve(l, dp)
	}
}

// polazisteMedjuletve je vrijednost međuletve kojoj se dodaje promjena
// susjeda. Obično je to izmjereni srednjak 24 sata do izdanja, pa se promjena
// susjeda broji od njihova dana 0. Kad srednjaka nema (mjerni uređaj ne
// javlja, a ručno je očitanje jedno na dan), polazište je satni lanac u satu
// izdanja, a promjena se broji od sata izdanja. Bez toga bi letva pokazivala
// čisti satni lanac, a susjedi lanac i dnevni model zajedno (Dalj, 13. 12.
// 2026.).
type polazisteMedjuletve struct {
	vrijednost float64
	odSata     bool
}

// Stranica u Sada stavlja zadnje mjerenje (sadaMjerenjem), a broj lanca
// ostaje u Izracunato. Uz jutarnje ručno očitanje i izdanje u 19 h polazište
// je zato Izracunato: promjena susjeda broji se od 19 h, pa i polazište mora
// biti iz 19 h.
func (u ulazPrikaza) polazisteMedjuletve(l PregledLetve) (polazisteMedjuletve, bool) {
	if v, ima := u.srednjak[l.Letva]; ima {
		return polazisteMedjuletve{vrijednost: v}, true
	}
	if v, ima := l.Izracunato["vodostaj"]; ima {
		return polazisteMedjuletve{vrijednost: v, odSata: true}, true
	}
	v, ima := l.Sada["vodostaj"]
	return polazisteMedjuletve{vrijednost: v, odSata: true}, ima
}

// nula je vrijednost dnevne prognoze susjeda od koje se broji promjena.
func (p polazisteMedjuletve) nula(dnevne []prognoza.DnevnaIzdana, izdanoH int64) (float64, bool) {
	if !p.odSata {
		return danNula(dnevne)
	}
	v, ok := dnevniU(dnevne, izdanoH)
	return v.Vrijednost, ok
}

// nizMedjuletve je niz međuletve: uz kombinaciju satni lanac i dnevni dio iz
// susjeda zajedno, kao ugađanje susjeda; inače po pravilu tablice, s dnevnim
// dijelom iz susjeda na mjestu dnevnog modela.
func (u ulazPrikaza) nizMedjuletve(l PregledLetve, dp izvorSata) nizPrikaza {
	satni := satniIzvor(l.Satno, u.izdanoH)
	q := spojiStupce([]int{0}, []izvorDana{izSatnog}, map[izvorDana]izvorSata{izSatnog: satniIzvor(l.SatnoQ, u.izdanoH)}, SatiPrikaza)
	if u.nacin == models.PrognozaKombinacija {
		return nizPrikaza{Cm: ugodi(satni, dp), Q: q}
	}
	odDana := 0
	if u.nacin == models.PrognozaDnevni {
		odDana = 1
	}
	ima := func(t int64) bool { _, ok, _ := dp(int(t - u.izdanoH)); return ok }
	izvori := izvoriPo(odDana, l.Satno, ima, u.ciljevi)
	fje := map[izvorDana]izvorSata{izSatnog: satni, izDnevnog: dp}
	return nizPrikaza{Cm: spojiStupce(sidraDana(u.ciljevi, u.izdanoH), izvori, fje, SatiPrikaza), Q: q}
}

// dnevniIzSusjeda je dnevni dio letve iz dnevnih modela susjeda: polazište
// letve i promjena dnevne prognoze svakog susjeda, utegnuta po kilometru (w
// je udio uzvodnog). Granice raspona idu istim putem.
func dnevniIzSusjeda(w float64, p polazisteMedjuletve, gore, dolje []prognoza.DnevnaIzdana, izdanoH int64) izvorSata {
	nulaG, imaG := p.nula(gore, izdanoH)
	nulaD, imaD := p.nula(dolje, izdanoH)
	polaziste := p.vrijednost
	return func(h int) (tockaPrikaza, bool, bool) {
		g, okG := dnevniU(gore, izdanoH+int64(h))
		d, okD := dnevniU(dolje, izdanoH+int64(h))
		if !imaG || !imaD || !okG || !okD {
			return tockaPrikaza{}, false, false
		}
		uz := func(a, b float64) float64 { return polaziste + w*(a-nulaG) + (1-w)*(b-nulaD) }
		v := PregledVrijednost{Vrijednost: uz(g.Vrijednost, d.Vrijednost), Dolje: uz(g.Dolje, d.Dolje),
			Gore: uz(g.Gore, d.Gore), BoljaOdPostojanosti: true}
		return tockaPrikaza{PregledVrijednost: v, Ima: true, Susjedi: 1}, true, false
	}
}

// protokIzKrivulja daje protok vrijednostima iz susjeda: krivuljom letve,
// s rasponom kroz nju, kao satni lanac. Letva bez krivulje ondje protoka
// nema.
func (u ulazPrikaza) protokIzKrivulja(out map[string]nizPrikaza) {
	for kod, n := range out {
		for h, t := range n.Cm {
			if t.Ima && t.Susjedi > 0 && h < len(n.Q) {
				n.Q[h] = qIzKrivulje(u.krivulje[kod], u.izdanoH+int64(h), t)
			}
		}
	}
}

// qIzKrivulje je protok vrijednosti iz krivulje koja vrijedi u satu sat.
func qIzKrivulje(krivulje []models.HQKrivulja, sat int64, cm tockaPrikaza) tockaPrikaza {
	k := prognoza.KrivuljaZa(krivulje, time.Unix(sat*3600, 0).UTC())
	if k == nil {
		return tockaPrikaza{}
	}
	q, qd, qg, ok := prognoza.UProtok(k, cm.Vrijednost, cm.Dolje, cm.Gore)
	if !ok {
		return tockaPrikaza{}
	}
	return tockaPrikaza{PregledVrijednost: PregledVrijednost{Vrijednost: q, Dolje: qd, Gore: qg, BoljaOdPostojanosti: true},
		Ima: true, Dnevni: cm.Dnevni, Susjedi: cm.Susjedi}
}

// krivuljeSusjeda čita krivulje protoka letvi kojima vrijednost dolazi iz
// susjeda; letva bez krivulje ili bez arhive ostaje bez protoka uz p.
func (h *PrognozeHandler) krivuljeSusjeda(ctx context.Context) map[string][]models.HQKrivulja {
	out := map[string][]models.HQKrivulja{}
	if h.arhiva == nil {
		return out
	}
	a := h.arhiva()
	if a == nil {
		return out
	}
	for _, s := range letveSPosudbom() {
		if k, err := a.Krivulje(ctx, s.Letva); err == nil && len(k) > 0 {
			out[s.Letva] = k
		}
	}
	return out
}
