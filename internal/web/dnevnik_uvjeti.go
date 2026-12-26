package web

import (
	"errors"
	"net/http"
	"strconv"
	"strings"

	"gocop/internal/models"
	"gocop/internal/service"
)

func tekstObrasca(r *http.Request, polje, prijePolje string) (novi, prije string, dirano, imaPrije bool) {
	novi = strings.TrimSpace(r.FormValue(polje))
	if p, ima := r.Form[prijePolje]; ima && len(p) > 0 {
		prije = p[0]
		return novi, prije, !service.IstiTekstObrasca(novi, prije), true
	}
	return novi, "", true, false
}

func prilikaObrasca(r *http.Request, polje, prijePolje string, stari *float64, decimala int) (novi, prije *float64, dirano, imaPrije bool) {
	unos := strings.TrimSpace(r.FormValue(polje))
	p, ima := r.Form[prijePolje]
	if !ima || len(p) == 0 {
		return zadrziBroj(stari, unos, decimala), nil, true, false
	}
	prije = parseOptionalFloat(p[0])
	novi = zadrziBroj(prije, unos, decimala)
	return novi, prije, !service.IstiBrojObrasca(novi, prije), true
}

func procitajOcjenu(s string) int {
	n, err := strconv.Atoi(strings.TrimSpace(s))
	if err != nil {
		return 0
	}
	return n
}

func ocjenaObrasca(r *http.Request) (novi, prije int, dirano, imaPrije bool) {
	novi = procitajOcjenu(r.FormValue("rating"))
	if p, ima := r.Form["rating_prije"]; ima && len(p) > 0 {
		prije = procitajOcjenu(p[0])
		return novi, prije, novi != prije, true
	}
	return novi, 0, true, false
}

func stavkeObrasca(r *http.Request, nameKey, nKey, prijeKey, sto string) (novi, prije string, dirano, imaPrije bool, err error) {
	stavke, err := countRows(r, nameKey, nKey)
	if err != nil {
		return "", "", false, false, errors.New(porukaBroja(sto, err))
	}
	novi = models.JoinCounts(stavke)
	if p, ima := r.Form[prijeKey]; ima && len(p) > 0 {
		prije = p[0]
		return novi, prije, !service.IsteStavkeObrasca(novi, prije), true, nil
	}
	return novi, "", true, false, nil
}

func prilikeIzObrasca(r *http.Request, sh *models.JournalSheet, ob *service.ObrazacUvjeta) {
	ob.List.Temperature, ob.Prije.Temperature, ob.Dirano.Temperature, ob.ImaPrije.Temperature = prilikaObrasca(r, "temperature", "temperature_prije", sh.Temperature, 0)
	ob.List.WindFrom, ob.Prije.WindFrom, ob.Dirano.WindFrom, ob.ImaPrije.WindFrom = prilikaObrasca(r, "wind_from", "wind_from_prije", sh.WindFrom, 0)
	ob.List.WindTo, ob.Prije.WindTo, ob.Dirano.WindTo, ob.ImaPrije.WindTo = prilikaObrasca(r, "wind_to", "wind_to_prije", sh.WindTo, 0)
	ob.List.Pressure, ob.Prije.Pressure, ob.Dirano.Pressure, ob.ImaPrije.Pressure = prilikaObrasca(r, "pressure", "pressure_prije", sh.Pressure, 0)
	ob.List.Precipitation, ob.Prije.Precipitation, ob.Dirano.Precipitation, ob.ImaPrije.Precipitation = prilikaObrasca(r, "precipitation", "precipitation_prije", sh.Precipitation, 1)
}

func vodostajiIzObrasca(r *http.Request, naListu string, ob *service.ObrazacUvjeta) {
	ob.List.WaterLevels, ob.Dirano.WaterLevels = vodostajiObrasca(r, naListu)
	if p, ima := r.Form["vodostaji_prije"]; ima && len(p) > 0 {
		ob.Prije.WaterLevels, ob.ImaPrije.WaterLevels = p[0], true
	}
}

// najviseSukobaZnakova: poruka o listu ide kroz adresu, pa se dug tekst krati
const najviseSukobaZnakova = 300

// porukaSpremanjaUvjeta slaže poruku nakon spremanja uvjeta; kad je isto polje
// u međuvremenu promijenjeno, navodi koje je i što je ondje pisalo. Ne kaže
// tko: nakon „Natrag” to može biti i ista osoba.
func porukaSpremanjaUvjeta(sukobi []service.SukobPolja) string {
	if len(sukobi) == 0 {
		return "Uvjeti na listu su spremljeni."
	}
	var promijenjeno []string
	var zadrzaniVodostaji string
	for _, s := range sukobi {
		if s.Zadrzano {
			zadrzaniVodostaji = s.Bilo
			continue
		}
		promijenjeno = append(promijenjeno, opisSukobaPolja(s))
	}
	poruka := "Uvjeti na listu su spremljeni."
	if len(promijenjeno) > 0 {
		poruka += " U međuvremenu je bilo promijenjeno i: " + strings.Join(promijenjeno, "; ") + "."
	}
	if zadrzaniVodostaji != "" {
		poruka += " Polje Vodostaji nije ispražnjeno jer je ondje u međuvremenu upisano „" + skrati(zadrzaniVodostaji, najviseSukobaZnakova) + "”."
	}
	return poruka
}

func opisSukobaPolja(s service.SukobPolja) string {
	if s.Bilo == "" {
		return s.Polje + " (bilo je prazno)"
	}
	return s.Polje + " (pisalo je „" + skrati(s.Bilo, najviseSukobaZnakova) + "”)"
}
