package pomocnik

// Poruke grešaka alata (plan „Poruke grešaka alata”, 4. 12. 2026.). Model
// je nakon greške često ponavljao isti poziv. Zato svaka greška upita kaže
// što je krivo i koji je sljedeći korak, a greška računala kaže da poziv ne
// treba ponavljati. Isti tekst dobivaju Letvica i vanjski MCP klijent, jer
// oba čitaju grešku iz Servis.Pozovi.

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"reflect"
	"strings"
)

// GreskaUpita je greška u pozivu koju model može ispraviti: krivi ili
// nepotpuni parametri, ili ono što traži ne postoji. Poruka kaže što
// učiniti. Uzrok je sentinel (npr. ErrNemaLetve), za errors.Is.
type GreskaUpita struct {
	Poruka string
	uzrok  error
}

func (g *GreskaUpita) Error() string { return g.Poruka }

func (g *GreskaUpita) Unwrap() error { return g.uzrok }

// upita je greška upita s porukom; prvi %w u obliku nije dopušten
func upita(oblik string, a ...any) error {
	return &GreskaUpita{Poruka: fmt.Sprintf(oblik, a...)}
}

// upitaZbog je greška upita s porukom i sentinelom uzroka
func upitaZbog(uzrok error, oblik string, a ...any) error {
	return &GreskaUpita{Poruka: fmt.Sprintf(oblik, a...), uzrok: uzrok}
}

// NemaPodataka je greška kad traženog podatka na ovom računalu nema: nije
// upisan, nije preuzet ili se ne prati. To nije kvar, pa model dobiva poruku
// kakva jest, uz uputu da poziv ne ponavlja. Prije je takva greška išla
// modelu kao greška računala, bez razloga.
func NemaPodataka(oblik string, a ...any) error {
	return &GreskaUpita{Poruka: fmt.Sprintf(oblik, a...) + " Ne ponavljaj poziv; reci korisniku da toga sad nema."}
}

// greskaRacunala je greška koja nije do upita: baza, arhiva, mreža. Poruka
// modelu kaže samo da poziv ne treba ponavljati. Izvorna greška (staza
// datoteke, SQL) ide u dnevnik programa i zapis poziva, ne modelu, da je
// ne prepiše korisniku.
type greskaRacunala struct {
	alat  string
	uzrok error
}

func (g *greskaRacunala) Error() string {
	return fmt.Sprintf("Alat %s nije uspio zbog greške na ovom računalu. To nije greška u upitu: "+
		"ne ponavljaj poziv, reci korisniku da podatak trenutno nije dostupan.", g.alat)
}

func (g *greskaRacunala) Unwrap() error { return g.uzrok }

// porukaGreske: greška upita ide kakva jest, sve ostalo kao greška računala
func porukaGreske(alat string, err error) error {
	var u *GreskaUpita
	if err == nil || errors.As(err, &u) {
		return err
	}
	log.Printf("pomoćnik: alat %s nije uspio: %v", alat, err)
	return &greskaRacunala{alat: alat, uzrok: err}
}

// tekstZapisa je tekst greške za zapis poziva: uz grešku računala i uzrok
func tekstZapisa(err error) string {
	var g *greskaRacunala
	if errors.As(err, &g) {
		return g.Error() + " Uzrok: " + g.uzrok.Error()
	}
	return err.Error()
}

// parametar je jedan parametar iz sheme alata
type parametar struct {
	Type        string `json:"type"`
	Description string `json:"description"`
}

// shemaUlaza je ono iz sheme što treba provjeri ulaza
type shemaUlaza struct {
	Properties map[string]parametar `json:"properties"`
	Required   []string             `json:"required"`
}

// provjeriUlaz traži JSON objekt i sve obavezne parametre (ni prazne ni
// null), prije nego što alat išta pročita
func provjeriUlaz(a *Alat, ulaz json.RawMessage) error {
	var shema shemaUlaza
	_ = json.Unmarshal(a.Ulaz, &shema) // valjanost sheme provjerava provjeriAlat
	if len(strings.TrimSpace(string(ulaz))) == 0 {
		ulaz = json.RawMessage(`{}`)
	}
	var polja map[string]json.RawMessage
	if err := json.Unmarshal(ulaz, &polja); err != nil || polja == nil {
		return upita("Ulaz alata %s nije valjan JSON objekt. Pošalji parametre kao objekt, npr. %s.", a.Ime, primjerUlaza(shema))
	}
	for _, ime := range shema.Required {
		if prazanParametar(polja[ime]) {
			return upita("Nedostaje obavezni parametar %s (%s). Pozovi ponovno s njim.", ime, shema.Properties[ime].Description)
		}
	}
	return nil
}

// prazanParametar: nema ga, null je ili prazan tekst
func prazanParametar(v json.RawMessage) bool {
	if len(v) == 0 || string(v) == "null" {
		return true
	}
	var s string
	return json.Unmarshal(v, &s) == nil && strings.TrimSpace(s) == ""
}

// primjerUlaza je mali primjer objekta s prvim obaveznim parametrom
func primjerUlaza(shema shemaUlaza) string {
	if len(shema.Required) == 0 {
		return "{}"
	}
	ime := shema.Required[0]
	if shema.Properties[ime].Type == "string" {
		return fmt.Sprintf(`{"%s": "…"}`, ime)
	}
	return fmt.Sprintf(`{"%s": …}`, ime)
}

// porukaUlaza je greška čitanja ulaza riječima: koji parametar i kakav
// treba biti
func porukaUlaza(alat string, err error) error {
	var tip *json.UnmarshalTypeError
	if errors.As(err, &tip) && tip.Field != "" {
		polje := tip.Field[strings.LastIndex(tip.Field, ".")+1:]
		if vrstaVrijednosti(tip.Type) == "broj" && vrstaJSON(tip.Value) == "broj" {
			return upita("Parametar %s mora biti cijeli broj, bez decimala. Pozovi ponovno s ispravnim parametrom.", polje)
		}
		return upita("Parametar %s mora biti %s, a ne %s. Pozovi ponovno s ispravnim parametrom.",
			polje, vrstaVrijednosti(tip.Type), vrstaJSON(tip.Value))
	}
	return upita("Ulaz alata %s nije valjan JSON objekt. Pošalji parametre kao objekt, npr. {\"ime\": \"…\"}.", alat)
}

// procitajUlazStrogo je procitajUlaz za alat čija shema ne dopušta druge
// parametre (additionalProperties: false): nepoznat parametar odbija s
// popisom dopuštenih
func procitajUlazStrogo(alat string, ulaz json.RawMessage, v any) error {
	if len(ulaz) == 0 {
		return nil
	}
	dec := json.NewDecoder(bytes.NewReader(ulaz))
	dec.DisallowUnknownFields()
	err := dec.Decode(v)
	if err == nil {
		return nil
	}
	if polje, ok := strings.CutPrefix(err.Error(), "json: unknown field "); ok {
		return upita("Parametar %s ne postoji u alatu %s. Dopušteni su: %s. Pozovi ponovno samo s njima.",
			strings.Trim(polje, `"`), alat, strings.Join(parametriUlaza(v), ", "))
	}
	return porukaUlaza(alat, err)
}

// parametriUlaza su JSON imena polja strukture ulaza
func parametriUlaza(v any) []string {
	t := reflect.TypeOf(v)
	for t.Kind() == reflect.Pointer {
		t = t.Elem()
	}
	var imena []string
	for i := range t.NumField() {
		if ime, _, _ := strings.Cut(t.Field(i).Tag.Get("json"), ","); ime != "" && ime != "-" {
			imena = append(imena, ime)
		}
	}
	return imena
}

// vrstaVrijednosti je vrsta Go vrijednosti riječima
func vrstaVrijednosti(t reflect.Type) string {
	if t == nil {
		return "druge vrste"
	}
	for t.Kind() == reflect.Pointer {
		t = t.Elem()
	}
	switch t.Kind() {
	case reflect.String:
		return "tekst"
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64, reflect.Uint, reflect.Uint8,
		reflect.Uint16, reflect.Uint32, reflect.Uint64, reflect.Float32, reflect.Float64:
		return "broj"
	case reflect.Bool:
		return "true ili false"
	case reflect.Slice, reflect.Array:
		return "popis"
	}
	return "objekt"
}

// vrstaJSON je vrsta JSON vrijednosti riječima
func vrstaJSON(v string) string {
	switch {
	case v == "string":
		return "tekst"
	case v == "number" || strings.HasPrefix(v, "number "):
		return "broj"
	case v == "bool":
		return "true ili false"
	case v == "array":
		return "popis"
	}
	return "objekt"
}

// savjeti uz prazan popis koji dijeli više alata
const (
	savjetRegistra = "skrati query ili makni filtar sektora i područja"
	savjetFiltra   = "makni filtar vode, sektora ili područja"
)

// napomenaPraznog je napomena uz prazan popis: nije greška, ali isti upit
// ne treba ponavljati
func napomenaPraznog(ukupno int, savjet string) string {
	if ukupno > 0 {
		return ""
	}
	return "Nema pogodaka za ovaj upit. Isti upit ne ponavljaj; " + savjet + " ili reci korisniku da nema podataka."
}
