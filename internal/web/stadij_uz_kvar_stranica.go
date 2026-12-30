package web

import (
	"context"
	"strings"
	"time"

	"github.com/google/uuid"

	"gocop/internal/models"
	"gocop/internal/service"
)

// kvarNaStranici primjenjuje stadij uz kvar mjernog uređaja na očitanja
// stranice letve i izvješća letve (Odluke (23. 12. 2026.)). Vrijednost
// uređaja pod ručnom oznakom (A) nema stadij i dobiva sivu značku „u
// kvaru”, a vrh stranice tada pokazuje zadnje dobro očitanje i stadij iz
// njega. U B i C stadij ostaje, s dodatkom „nije potvrđeno” ili „nije
// provjereno”. Bez provjere kvara i bez kvara ništa se ne mijenja. Kvarovi
// se gledaju u cijelom prikazanom razdoblju, i najmanje ProzorDobrog, pa
// sati iz kvara koji je prestao ostaju nepotvrđeni.
func (h *ReadingsHandler) kvarNaStranici(ctx context.Context, data *ReadingHistoryData, st *models.Station, sva []models.Reading) {
	p := h.provjeraKvara()
	if p == nil || st == nil {
		return
	}
	sad := p.Sada()
	od := sad.Add(-service.ProzorDobrog)
	if n := len(sva); n > 0 && sva[n-1].MeasuredAt.Before(od) {
		od = sva[n-1].MeasuredAt
	}
	k := p.Trenutno(ctx, st, od)
	data.kvarLetve = k
	stanja := stanjaNaStranici(k, sva, sad)
	data.postaviStanjaKvara(stanja)
	if data.Latest == nil {
		return
	}
	s, ima := stanjeVrha(k, stanja, *data.Latest, sad)
	if !ima {
		return
	}
	data.VrhKvara = velikoSlovo(s.Razlog) + "."
	switch s.Slucaj {
	case service.KvarOznacen:
		data.vrhUA(zadnjeDobroNaStranici(sva, k, sad), k.Neprovjeren())
	case service.KvarNepotvrden:
		data.vrhUB(zadnjeDobroNaStranici(sva, k, sad), s, sad)
	}
}

// vrhUB je stadij na vrhu stranice u slučaju B: viši od dvaju, iz zadnjeg
// očitanja i iz zadnjeg dobrog d (Odluke (23. 12. 2026.)). Kad je viši iz
// d, uz njega piše iz kojeg očitanja i „nije potvrđeno”, a broj na vrhu
// ostaje zadnje očitanje uređaja.
func (data *ReadingHistoryData) vrhUB(d *models.Reading, s service.StanjeOcitanja, sad time.Time) {
	if d == nil || d.Phase.Severity() <= data.Latest.Phase.Severity() || !d.Phase.InForce() {
		return
	}
	k := &models.StadijUzKvar{Dobro: d, Dodatak: s.Dodatak()}
	data.VrhStadij = &ZnackaStadija{Tekst: d.Phase.Label() + dodatakStadija(k, sad), Razred: d.Phase.BadgeClass()}
}

// stanjeVrha je slučaj kvara zadnjeg očitanja za vrh stranice; false kad
// vrh o kvaru ništa ne piše.
func stanjeVrha(k service.KvarLetve, stanja map[uuid.UUID]service.StanjeOcitanja, zadnje models.Reading, sad time.Time) (service.StanjeOcitanja, bool) {
	if k.UredjajOznacen(zadnje, sad) {
		// i uređaj koji od oznake šuti: zadnje očitanje je prije nje
		return service.StanjeOcitanja{Slucaj: service.KvarOznacen, Razlog: service.RazlogKvaraOperatera}, true
	}
	s, ima := stanja[zadnje.ID]
	// „nije provjereno” govori o stadiju, a ispod pragova ga nema; u B
	// rečenica ostaje, jer uređaj koji stoji prenisko može skrivati visoku
	// vodu
	return s, ima && (s.Slucaj != service.KvarNeprovjeren || zadnje.Phase.InForce())
}

// vrhUA je vrh stranice u slučaju A: zadnje dobro očitanje d i stadij iz
// njega, a bez d „—” umjesto broja uređaja u kvaru. Kad se kvar ne da
// provjeriti, ne zna se je li dobrog stvarno nema, pa uz „—” stoji siva
// značka „nije provjereno”, a rečenica kaže zašto, isto kao na popisu.
func (data *ReadingHistoryData) vrhUA(d *models.Reading, neprovjereno bool) {
	if d != nil {
		data.Latest, data.VrhIzDobrog = d, true
		return
	}
	// broj s vrha je vrijednost uređaja u kvaru: ne stoji kao vodostaj, a
	// kota i protok iz njega se ne računaju
	vrh := *data.Latest
	vrh.Phase = models.PhaseUnknown
	data.Latest, data.VrhBezDobrog = &vrh, true
	if neprovjereno {
		data.VrhStadij = znackaNeprovjereno()
		data.VrhKvara += " " + velikoSlovo(service.RazlogProvjeraNeRadi) + "."
		return
	}
	data.VrhKvara += " " + velikoSlovo(nemaDobrogUProzoru) + "."
}

// nemaDobrogUProzoru je natpis uz letvu čiji je uređaj označen u kvaru, a
// dobrog očitanja nema u service.ProzorDobrog (14 dana).
const nemaDobrogUProzoru = "nema dobrog očitanja u zadnjih 14 dana"

// bezPonavljanjaOkvira miče rečenicu ispod stadija kad isto već piše u
// okviru na vrhu stranice: u A „Mjerni uređaj je u kvaru.” uz okvir ručne
// oznake (OznakaKvara), a u B razlog uz okvir prepoznatog kvara
// (KvarMjerila). Bez okvira, npr. kad uređaj čeka ručno očitanje, rečenica
// ostaje.
func bezPonavljanjaOkvira(data *ReadingHistoryData) {
	if data.OznakaKvara != nil {
		uKvaru := velikoSlovo(service.RazlogKvaraOperatera) + "."
		if ostatak, ima := strings.CutPrefix(data.VrhKvara, uKvaru); ima {
			data.VrhKvara = strings.TrimSpace(ostatak)
		}
	}
	if data.KvarMjerila == nil || data.Latest == nil {
		return
	}
	s, ima := data.KvarOcitanja[data.Latest.ID]
	if !ima || s.Slucaj != service.KvarNepotvrden {
		return
	}
	naslov := service.RazlogVjerojatnogKvara
	if data.KvarMjerila.NaDnu {
		naslov = service.RazlogVodeIspodDosega
	}
	if s.Razlog == naslov {
		data.VrhKvara = ""
	}
}

// postaviStanjaKvara upisuje slučajeve kvara očitanja za tablicu: značku
// „u kvaru” za A i dodatak uz stadij za B i C.
func (data *ReadingHistoryData) postaviStanjaKvara(stanja map[uuid.UUID]service.StanjeOcitanja) {
	if len(stanja) == 0 {
		return
	}
	data.KvarOcitanja = stanja
	data.UKvaru, data.DodatakStadija = map[uuid.UUID]bool{}, map[uuid.UUID]string{}
	for id, s := range stanja {
		if s.Slucaj == service.KvarOznacen {
			data.UKvaru[id] = true
		} else {
			data.DodatakStadija[id] = " · " + s.Dodatak()
		}
	}
}

// stanjaNaStranici su slučajevi kvara očitanja stranice koja nisu bez
// kvara; vrijednosti u A gube stadij. Ručni upis nije s uređaja, pa ga
// kvar uređaja ne dira, ni kad je označen sumnjivim ili je samo
// temperatura vode (tablica, Excel i Word čitaju istu mapu).
func stanjaNaStranici(k service.KvarLetve, sva []models.Reading, sad time.Time) map[uuid.UUID]service.StanjeOcitanja {
	stanja := map[uuid.UUID]service.StanjeOcitanja{}
	for i := range sva {
		if sva[i].Source == models.ReadingSourceManual {
			continue
		}
		s := k.Za(sva[i])
		// „Provjera ne radi” govori o današnjem stanju, a ne o očitanjima
		// od prije više tjedana
		if s.Slucaj == service.BezKvara || s.Slucaj == service.KvarNeprovjeren && sad.Sub(sva[i].MeasuredAt) > service.ProzorDobrog {
			continue
		}
		stanja[sva[i].ID] = s
		if s.Slucaj == service.KvarOznacen {
			sva[i].Phase = models.PhaseUnknown
		}
	}
	return stanja
}

// zadnjeDobroNaStranici je najnovije očitanje čiji vodostaj diže stadij, a
// nije ni A ni B (KvarLetve.Dobro), u zadnjih service.ProzorDobrog; nil kad
// ga nema. Isto pravilo kao service.ProvjeraKvara.ZadnjeDobro za popise.
func zadnjeDobroNaStranici(sva []models.Reading, k service.KvarLetve, sad time.Time) *models.Reading {
	for i := range sva {
		o := sva[i]
		if sad.Sub(o.MeasuredAt) > service.ProzorDobrog {
			return nil
		}
		if o.LevelCm != nil && !o.VodostajIzvanStadija() && k.Dobro(o) {
			return &o
		}
	}
	return nil
}
