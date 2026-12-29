package web

import (
	"context"
	"log"
	"net/http"

	"gocop/internal/models"
	"gocop/internal/service"
)

// kvarNacrta upisuje u stranicu nacrta pitanje uz vodostaj mjernog uređaja
// koji je označen kao pokvaren. Osobi koja je nacrt sastavila daje i očitanja
// za izbor; kad se ne daju pročitati, vodostaj se i dalje može upisati.
// Ostalima kaže od koga se ispravak traži i smiju li sami sastaviti nov nacrt.
func (h *AktiHandler) kvarNacrta(ctx context.Context, s *service.AktService, a *models.Akt, data *AktiPageData) {
	if data.PitanjeKvara = s.PitanjeKvaraZaOvjeru(ctx, a); data.PitanjeKvara == "" {
		return
	}
	data.SmijeZamijenitiVodostaj = data.SmijeUreditiNacrt
	if !data.SmijeZamijenitiVodostaj {
		data.TkoMijenjaVodostaj, data.SmijeNoviNacrt = service.TkoMijenjaVodostaj(a), service.SmijeSastaviti(data.Permissions, a)
		return
	}
	izbor, err := s.IzborZaZamjenu(ctx, a)
	if err != nil {
		log.Printf("akt %s: očitanja za zamjenu vodostaja: %v", a.ID, err)
	}
	data.Ocitanja = izbor
	data.RucniVodostaj = h.rucniVodostajAkta(ctx, h.letvaAkta(ctx, a.StationID), "", "")
}

// HandleVodostaj zamjenjuje u nacrtu vodostaj mjernog uređaja u kvaru drugim
// očitanjem ili rukom upisanim vodostajem; upisani ide i u Očitanja letve.
func (h *AktiHandler) HandleVodostaj(w http.ResponseWriter, r *http.Request) {
	u, perms, _ := h.base(r)
	s, a := h.ucitaj(w, r)
	if a == nil {
		return
	}
	z := service.ZahtjevAkta{StationID: a.StationID, OcitanjeID: r.FormValue("ocitanje_id")}
	err := rucnoOcitanje(&z, h.letvaAkta(r.Context(), a.StationID), r.Form)
	var rucniUvod bool
	if err == nil {
		_, rucniUvod, err = s.ZamijeniVodostaj(r.Context(), perms, u, a.ID, z)
	}
	if err != nil {
		redirectWith(w, r, "/akti/"+a.ID+"#vodostaj", "error", err.Error())
		return
	}
	poruka := "Vodostaj u nacrtu je zamijenjen. " + h.upisiRucnoOcitanje(r.Context(), perms, u, z)
	if rucniUvod {
		poruka += "Uvod je bio ručno ispravljen, pa je složen iznova. "
	}
	redirectWith(w, r, "/akti/"+a.ID, "success", poruka+"Pročitaj tekst i provjeri odgovara li stadij novom vodostaju.")
}
