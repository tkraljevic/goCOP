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
// provjereno”. Bez provjere kvara i bez kvara ništa se ne mijenja.
func (h *ReadingsHandler) kvarNaStranici(ctx context.Context, data *ReadingHistoryData, st *models.Station, sva []models.Reading) {
	p := h.provjeraKvara()
	if p == nil || st == nil {
		return
	}
	k := p.Trenutno(ctx, st)
	sad := time.Now()
	stanja := map[uuid.UUID]service.StanjeOcitanja{}
	for i := range sva {
		s := k.Za(sva[i])
		// „Provjera ne radi” govori o današnjem stanju, a ne o očitanjima
		// od prije više tjedana
		if s.Slucaj == service.KvarNeprovjeren && sad.Sub(sva[i].MeasuredAt) > service.ProzorDobrog {
			continue
		}
		if s.Slucaj == service.BezKvara {
			continue
		}
		stanja[sva[i].ID] = s
		if s.Slucaj == service.KvarOznacen {
			sva[i].Phase = models.PhaseUnknown
		}
	}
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
	if data.Latest == nil {
		return
	}
	s, ima := stanja[data.Latest.ID]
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

// zadnjeDobroNaStranici je najnovije očitanje čiji vodostaj diže stadij, a
// nije pod ručnom oznakom kvara, u zadnjih service.ProzorDobrog; nil kad ga
// nema. Isto pravilo kao service.ProvjeraKvara.ZadnjeDobro za popise.
func zadnjeDobroNaStranici(sva []models.Reading, k service.KvarLetve, sad time.Time) *models.Reading {
	for i := range sva {
		o := sva[i]
		if sad.Sub(o.MeasuredAt) > service.ProzorDobrog {
			return nil
		}
		if o.LevelCm != nil && !o.VodostajIzvanStadija() && !k.PodOznakom(o) {
			return &o
		}
	}
	return nil
}
