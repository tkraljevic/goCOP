package web

import (
	"context"
	"errors"
	"log"
	"net/http"

	"gocop/internal/models"
)

const porukaLetvaNeCitaju = "Podaci letve trenutačno se ne daju pročitati. Pokušaj ponovno."

// ucitajLetvu čita postaju ili objekt i razlikuje grešku čitanja (500 s
// porukom, greška ide u dnevnik osim kad je preglednik prekinuo zahtjev) od
// zapisa kojeg stvarno nema (404).
func (h *ReadingsHandler) ucitajLetvu(w http.ResponseWriter, r *http.Request, stationID, structureID string) (*models.Station, *models.Structure, bool) {
	station, structure, err := h.gauge(r, stationID, structureID)
	if err != nil {
		if !errors.Is(err, context.Canceled) {
			log.Printf("čitanje letve (%s/%s): %v", stationID, structureID, err)
		}
		http.Error(w, porukaLetvaNeCitaju, http.StatusInternalServerError)
		return nil, nil, false
	}
	if station == nil && structure == nil {
		http.NotFound(w, r)
		return nil, nil, false
	}
	return station, structure, true
}

// ucitajPostaju je ucitajLetvu za rute koje rade samo s postajom.
func (h *ReadingsHandler) ucitajPostaju(w http.ResponseWriter, r *http.Request, stationID string) (*models.Station, bool) {
	station, _, ok := h.ucitajLetvu(w, r, stationID, "")
	if !ok {
		return nil, false
	}
	return station, true
}
