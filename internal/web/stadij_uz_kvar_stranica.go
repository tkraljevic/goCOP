package web

import (
	"context"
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
	stanja := stanjaNaStranici(k, sva, sad)
	data.postaviStanjaKvara(stanja)
	if data.Latest == nil {
		return
	}
	s, ima := stanja[data.Latest.ID]
	if k.UredjajOznacen(*data.Latest, sad) {
		// i uređaj koji od oznake šuti: zadnje očitanje je prije nje
		s, ima = service.StanjeOcitanja{Slucaj: service.KvarOznacen, Razlog: service.RazlogKvaraOperatera}, true
	}
	if !ima {
		return
	}
	data.VrhKvara = velikoSlovo(s.Razlog) + "."
	if s.Slucaj != service.KvarOznacen {
		return
	}
	if d := zadnjeDobroNaStranici(sva, k, sad); d != nil {
		data.Latest, data.VrhIzDobrog = d, true
		return
	}
	vrh := *data.Latest
	vrh.Phase = models.PhaseUnknown
	data.Latest = &vrh
}

// bezPonavljanjaOkvira miče rečenicu ispod stadija u slučaju B kad isto već
// piše u okviru prepoznatog kvara na vrhu stranice (KvarMjerila). Bez
// okvira, npr. kad uređaj čeka ručno očitanje, rečenica ostaje.
func bezPonavljanjaOkvira(data *ReadingHistoryData) {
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
