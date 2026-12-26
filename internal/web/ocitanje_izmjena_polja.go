package web

import (
	"fmt"
	"log"
	"net/http"
	"net/url"
	"strings"

	"gocop/internal/models"
	"gocop/internal/service"
)

// dopuniIzmjenu pri spremanju izmjene očitanja čuva vrstu bilješke kad je
// obrazac nije dirao i zadržava stare vrijednosti polja koja uopće nisu bila
// u zahtjevu. Polje poslano prazno ostaje prazno — osoba ga je namjerno
// ispraznila.
func (h *ReadingsHandler) dopuniIzmjenu(r *http.Request, rd *models.Reading) error {
	if zadrziVrstu(r) {
		rd.VrstaBiljeske = service.ZadrziVrstuBiljeske
	}
	staro, err := h.readingService.Get(r.Context(), rd.ID)
	if err != nil {
		log.Printf("čitanje očitanja %s pri izmjeni: %v", rd.ID, err)
		return fmt.Errorf("očitanje se ne da pročitati")
	}
	if staro != nil {
		dopuniNeposlanaPolja(r.Form, rd, staro)
	}
	return nil
}

// dopuniNeposlanaPolja prepisuje na rd staru vrijednost svakog polja koje
// obrazac nije poslao.
func dopuniNeposlanaPolja(polja url.Values, rd, staro *models.Reading) {
	dopuniVrijednosti(polja, rd, staro)
	dopuniTekstove(polja, rd, staro)
	dopuniNacinProtoka(polja, rd, staro)
	dopuniObjekt(polja, rd, staro)
	dopuniZapornicu(polja, rd, staro)
	dopuniLed(polja, rd, staro)
}

func dopuniVrijednosti(polja url.Values, rd, staro *models.Reading) {
	if !polja.Has("level_cm") {
		rd.LevelCm = staro.LevelCm
	}
	if !polja.Has("level2_cm") {
		rd.Level2Cm = staro.Level2Cm
	}
	if !polja.Has("oborina_mm") {
		rd.RainMm = staro.RainMm
	}
	if !polja.Has("temp_c") {
		rd.TempC = staro.TempC
	}
	if !polja.Has("flow_m3s") {
		rd.FlowM3s = staro.FlowM3s
	}
}

func dopuniTekstove(polja url.Values, rd, staro *models.Reading) {
	if !polja.Has("temp_note") {
		rd.TempNote = staro.TempNote
	}
	if !polja.Has("flow_note") {
		rd.FlowNote = staro.FlowNote
	}
	if !polja.Has("source") {
		rd.Source = staro.Source
	}
	if !polja.Has("observer") {
		rd.Observer = staro.Observer
	}
	if !polja.Has("note") {
		rd.Note = staro.Note
	}
	if !polja.Has("vrsta_biljeske") {
		rd.VrstaBiljeske = service.ZadrziVrstuBiljeske
	}
}

// dopuniNacinProtoka čuva način mjerenja kad polje nije poslano i zadržava
// uvezeni „iz krivulje” kad ga je očitanje već nosilo, a obrazac ga vratio
// nepromijenjenog. Rukom promijenjen protok više nije iz krivulje: s tom bi ga
// oznakom kasniji ispravak vodostaja obrisao ili preračunao.
func dopuniNacinProtoka(polja url.Values, rd, staro *models.Reading) {
	if !polja.Has("flow_method") {
		rd.FlowMethod = staro.FlowMethod
		return
	}
	if staro.FlowMethod == models.FlowMethodKrivulja && istaDecimala(rd.FlowM3s, staro.FlowM3s) &&
		strings.EqualFold(strings.TrimSpace(polja.Get("flow_method")), models.FlowMethodKrivulja) {
		rd.FlowMethod = models.FlowMethodKrivulja
	}
}

func dopuniObjekt(polja url.Values, rd, staro *models.Reading) {
	if !polja.Has("structure_state") {
		rd.StructureState = staro.StructureState
	}
	if !polja.Has("ag_hours_1") {
		rd.AgHours1 = staro.AgHours1
	}
	if !polja.Has("ag_hours_2") {
		rd.AgHours2 = staro.AgHours2
	}
	if !polja.Has("ag_hours_3") {
		rd.AgHours3 = staro.AgHours3
	}
}

func dopuniZapornicu(polja url.Values, rd, staro *models.Reading) {
	if !polja.Has("gate") {
		rd.Gate, rd.GatePct = staro.Gate, staro.GatePct
		return
	}
	if rd.Gate == models.GateOpen && !polja.Has("gate_pct") {
		rd.GatePct = staro.GatePct
	}
}

func dopuniLed(polja url.Values, rd, staro *models.Reading) {
	if !polja.Has("led") {
		rd.Led, rd.LedPosto = staro.Led, staro.LedPosto
		return
	}
	if rd.Led == models.LedLedohod && !polja.Has("led_posto") {
		rd.LedPosto = staro.LedPosto
	}
}

// agregatiObrasca su polja za sate rada agregata u obrascu očitanja: na crpnoj
// stanici onoliko koliko stanica ima crpki (i sve već upisane), a na drugom
// objektu samo agregati koje očitanje već nosi, da se pri izmjeni ne izgube.
func agregatiObrasca(st *models.Structure, rd models.Reading) []PoljeAgregata {
	sati := rd.SatiAgregata()
	var out []PoljeAgregata
	if st.IsPumpingStation() {
		for i := range st.AgregataZaOcitanje(rd) {
			out = append(out, PoljeAgregata{Broj: i + 1, Sati: sati[i]})
		}
		return out
	}
	for i, v := range sati {
		if v != nil {
			out = append(out, PoljeAgregata{Broj: i + 1, Sati: v})
		}
	}
	return out
}
