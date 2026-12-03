package pomocnik

// Postavke modela za razgovor s Letvicom stoje uz bazu čvora, ne u bazi:
// baza se kopira i šalje, a ključ API-ja ne smije s njom. Adresa i ime
// modela su u pomocnik-model.json, ključ u pomocnik-model.kljuc s pravima
// 0600 (ista zamisao kao u goEMM-u). Ne putuju razmjenom: svaki čvor
// upisuje svoj model. Bez datoteke postavki Letvica se ne nudi.

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"log"
	"os"
	"path/filepath"
	"runtime"
	"strings"
)

// Imena datoteka uz gocop.db
const (
	DatotekaModela       = "pomocnik-model.json"
	DatotekaKljucaModela = "pomocnik-model.kljuc"
)

// UcitajPostavkeModela čita postavke iz mape baze. ok je false kad
// datoteke postavki nema: tada razgovora nema, a to nije greška.
func UcitajPostavkeModela(mapa string) (p PostavkeModela, ok bool, err error) {
	b, err := os.ReadFile(filepath.Join(mapa, DatotekaModela))
	if errors.Is(err, fs.ErrNotExist) {
		return PostavkeModela{}, false, nil
	}
	if err != nil {
		return PostavkeModela{}, false, err
	}
	if err := json.Unmarshal(b, &p); err != nil {
		return PostavkeModela{}, false, fmt.Errorf("%s nije ispravan JSON: %w", DatotekaModela, err)
	}
	p.Kljuc, err = procitajKljucModela(filepath.Join(mapa, DatotekaKljucaModela))
	if err != nil {
		return PostavkeModela{}, false, err
	}
	return p, true, nil
}

// procitajKljucModela: bez datoteke ključa ključ je prazan (lokalni
// poslužitelj ga ne treba). Ključ koji vide i drugi korisnici računala
// se ne koristi.
func procitajKljucModela(put string) (string, error) {
	b, err := os.ReadFile(put)
	if errors.Is(err, fs.ErrNotExist) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	if info, err := os.Stat(put); err == nil && runtime.GOOS != "windows" && info.Mode().Perm()&0o077 != 0 {
		return "", fmt.Errorf("%s smiju čitati i drugi korisnici računala; postavite prava 0600", DatotekaKljucaModela)
	}
	return strings.TrimSpace(string(b)), nil
}

// ZapisiPostavkeModela upisuje postavke i ključ (prazan ključ briše
// datoteku ključa). Ključ je od početka s pravima 0600.
func ZapisiPostavkeModela(mapa string, p PostavkeModela) error {
	if _, err := NoviModelAPI(p, nil); err != nil {
		return err
	}
	b, err := json.MarshalIndent(p, "", "  ")
	if err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(mapa, DatotekaModela), append(b, '\n'), 0o600); err != nil {
		return err
	}
	return zapisiKljucModela(filepath.Join(mapa, DatotekaKljucaModela), strings.TrimSpace(p.Kljuc))
}

// zapisiKljucModela piše ključ s pravima 0600; WriteFile ne mijenja prava
// postojeće datoteke, pa ih se postavlja i posebno
func zapisiKljucModela(put, kljuc string) error {
	if kljuc == "" {
		if err := os.Remove(put); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return err
		}
		return nil
	}
	if err := os.WriteFile(put, []byte(kljuc+"\n"), 0o600); err != nil {
		return err
	}
	return os.Chmod(put, 0o600)
}

// ModelCvora je model iz postavki uz bazu, ili nil kad ga nema ili se ne
// može složiti (to ide u dnevnik, čvor radi dalje bez Letvice)
func ModelCvora(mapa string) *ModelAPI {
	p, ok, err := UcitajPostavkeModela(mapa)
	if err != nil {
		log.Printf("Letvica nije uključena: %v", err)
		return nil
	}
	if !ok {
		return nil
	}
	m, err := NoviModelAPI(p, nil)
	if err != nil {
		log.Printf("Letvica nije uključena: %s: %v", DatotekaModela, err)
		return nil
	}
	return m
}
