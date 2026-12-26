package repository

import (
	"context"
	"database/sql"
	"encoding/json"
	"slices"
	"strings"

	"gocop/internal/ledger"
	"gocop/internal/models"
)

// Primjena verzija lista dnevnika. Isti list smiju prije razmjene mijenjati
// dva računala: izvođač ga potvrdi na jednom, nadzor na drugom, netko upiše
// vodostaj, a netko osoblje. Svaka verzija nosi cijeli list kakav je tada
// bio na tom računalu, pa zadnja sama ne zna za ono što je napisano drugdje.
// Površina se zato slaže iz svih živih verzija u knjizi, od najstarije
// (sloziListDnevnika):
//
//   - kad neka verzija nosi obje potvrde, vrijede njezin sadržaj i njezine
//     potvrde, a od više takvih zadnja: potvrđen list ne zamjenjuje verzija
//     bez potvrde;
//   - dok takve nema, sadržaj je iz zadnje verzije, a svaka strana zadrži
//     svoju prvu potvrdu. Čim su skupljene obje, list je potvrđen i kasnije
//     verzije ga više ne mijenjaju. Program potvrdu ne povlači;
//   - vodostaji ostaju dok ih kasnija verzija nije svjesno promijenila
//     (vodostajiLista). Tako ručni vodostaj upisan prije potvrde ostaje i na
//     listu koji su obje strane potvrdile na računalu koje za njega nije znalo.
//
// Ishod ovisi samo o skupu verzija, a ne o redu kojim su stigle. Primjena ne
// piše novu verziju. Zato sažimanje listu ostavlja sve različite verzije
// (pravilaSazimanja). Računalo na starijem izdanju i dalje pokazuje zadnju
// verziju, a nakon nadogradnje mu površinu ispravi obnova pri pokretanju.

// verzijaListaDnevnika je živa verzija lista iz knjige, s računalom koje ju
// je upisalo
type verzijaListaDnevnika struct {
	cvor string
	list models.JournalSheet
}

// listDnevnikaZaPovrsinu je verzija lista koja ide na površinu kad razmjena
// donese v: uvijek zadnja iz knjige, po pravilu djeteta dnevnika
// (dijeteDnevnikaZaPovrsinu). Primjenjuje se i kad je primljena starija, jer
// ona može nositi potvrdu ili vodostaj koji zadnja nema.
func listDnevnikaZaPovrsinu(ctx context.Context, rec *ledger.Recorder, v ledger.Version) (ledger.Version, bool, error) {
	zadnja, ima, err := izPovijesti(ctx, rec, v, func(povijest []ledger.Version) ledger.Version { return povijest[0] })
	if err != nil || !ima {
		return v, false, err
	}
	return dijeteDnevnikaZaPovrsinu(ctx, rec, zadnja)
}

// primijeniListDnevnika stavlja na površinu list primljene verzije v, složen
// iz svih njegovih verzija u knjizi
func primijeniListDnevnika(ctx context.Context, tx *sql.Tx, v ledger.Version) error {
	var l models.JournalSheet
	if err := json.Unmarshal(v.Payload, &l); err != nil {
		return err
	}
	return postaviListDnevnika(ctx, tx, v.EntityID, l)
}

// postaviListDnevnika stavlja na površinu list id složen iz njegovih verzija
// u knjizi, a list l kad ih knjiga nema
func postaviListDnevnika(ctx context.Context, tx *sql.Tx, id string, l models.JournalSheet) error {
	verzije, err := verzijeListaDnevnika(ctx, tx, id)
	if err != nil {
		return err
	}
	if len(verzije) > 0 {
		l = sloziListDnevnika(verzije)
	}
	_, err = tx.ExecContext(ctx, sheetUpsert, sheetArgs(&l)...)
	return err
}

// verzijeListaDnevnika su žive verzije lista id iz knjige, od najstarije.
// Verzija koja se ne da pročitati preskače se; kad je takva zadnja, grešku
// javlja primjena.
func verzijeListaDnevnika(ctx context.Context, tx *sql.Tx, id string) ([]verzijaListaDnevnika, error) {
	povijest, err := povijestTx(ctx, tx, EntityJournalSheets, id)
	var out []verzijaListaDnevnika
	for _, v := range slices.Backward(povijest) {
		x := verzijaListaDnevnika{cvor: v.NodeID}
		if !v.Archived && json.Unmarshal(v.Payload, &x.list) == nil {
			out = append(out, x)
		}
	}
	return out, err
}

// sloziListDnevnika je list kakav vrijedi po verzijama, od najstarije; barem
// jedna mora postojati
func sloziListDnevnika(verzije []verzijaListaDnevnika) models.JournalSheet {
	zadnja := zadnjaSObjePotvrde(verzije)
	l := verzije[0].list
	voda := vodostajiLista{prije: map[kljucVodostaja]bool{}}
	for i, v := range verzije {
		l = sPotvrdamaLista(v.list, l)
		voda.dodaj(v)
		if i == zadnja || zadnja < 0 && l.IsConfirmed() {
			break
		}
	}
	l.WaterLevels, l.VodostajiPrograma = voda.tekst, voda.programa
	return l
}

// zadnjaSObjePotvrde je mjesto zadnje verzije koja sama nosi obje potvrde, a
// -1 kad takve nema
func zadnjaSObjePotvrde(verzije []verzijaListaDnevnika) int {
	for i, v := range slices.Backward(verzije) {
		if v.list.IsConfirmed() {
			return i
		}
	}
	return -1
}

// sPotvrdamaLista je list l s potvrdama koje je list imao u ranijim
// verzijama: svaka strana potvrđuje jednom, pa ostaje njezina prva potvrda.
// List koji sam nosi obje potvrde zadrži svoje.
func sPotvrdamaLista(l, prije models.JournalSheet) models.JournalSheet {
	if l.IsConfirmed() {
		return l
	}
	if prije.ContractorConfirmedAt != nil {
		l.ContractorConfirmedBy, l.ContractorConfirmedAt = prije.ContractorConfirmedBy, prije.ContractorConfirmedAt
	}
	if prije.SupervisorConfirmedAt != nil {
		l.SupervisorConfirmedBy, l.SupervisorConfirmedAt = prije.SupervisorConfirmedBy, prije.SupervisorConfirmedAt
	}
	return l
}

// kljucVodostaja razlikuje vodostaje na listu: tekst bez viška razmaka i je
// li ga upisao program. Isti tekst upisan rukom nije isti upis.
type kljucVodostaja struct {
	tekst       string
	programskog bool
}

func vodostajiVerzije(l models.JournalSheet) kljucVodostaja {
	tekst := strings.Join(strings.Fields(l.WaterLevels), " ")
	return kljucVodostaja{tekst: tekst, programskog: tekst != "" && !l.RucniVodostaji()}
}

// vodostajiLista su vodostaji koji vrijede nakon dosad dodanih verzija.
// Verzija s vodostajima koje je list imao prije važećih nije ih mijenjala:
// njezino računalo za važeće nije znalo, pa nosi stare. Ni tekst programa ne
// zamjenjuje vodostaje upisane rukom na drugom računalu, jer program ručne
// ne mijenja kad za njih zna. Iznimka je računalo koje je već upisalo
// verziju s važećim vodostajima: ono za njih zna, pa je promjena svjesna.
// Kad osoba vrati stari tekst ili isprazni polje na računalu koje važeći
// tekst ima, a nije ga samo upisalo, spremanje to najprije zabilježi
// (zabiljeziVodostaje).
type vodostajiLista struct {
	tekst, programa string
	vazeci          kljucVodostaja
	znaju           map[string]bool         // računala koja su upisala verziju s važećim vodostajima
	prije           map[kljucVodostaja]bool // vodostaji iz ranijih verzija
}

// dodaj uzima u obzir sljedeću verziju, redom nastanka
func (w *vodostajiLista) dodaj(v verzijaListaDnevnika) {
	k := vodostajiVerzije(v.list)
	switch {
	case w.znaju == nil:
		w.vazeci, w.znaju = k, map[string]bool{}
	case k == w.vazeci:
	case w.svjesno(v.cvor, k):
		w.prije[w.vazeci] = true
		w.vazeci, w.znaju = k, map[string]bool{}
	default:
		w.prije[k] = true
		return
	}
	w.znaju[v.cvor] = true
	w.tekst, w.programa = v.list.WaterLevels, v.list.VodostajiPrograma
}

// svjesno javlja je li računalo cvor vodostaje k upisalo umjesto važećih, a
// ne prenijelo stare
func (w *vodostajiLista) svjesno(cvor string, k kljucVodostaja) bool {
	if w.znaju[cvor] {
		return true
	}
	rucni := w.vazeci.tekst != "" && !w.vazeci.programskog
	return !w.prije[k] && !(rucni && k.programskog)
}

// zabiljeziVodostaje prije spremanja lista s upiše u knjigu list kakav je sad
// na površini, kad bi složeni list inače zadržao njegove vodostaje: osoba je
// polje ispraznila ili vratila na raniji tekst, a ovo računalo važeće
// vodostaje samo je primilo. Tako i druga računala znaju da je promjena
// svjesna, bez novog polja u zapisu.
func (r *JournalRepository) zabiljeziVodostaje(ctx context.Context, tx *sql.Tx, kanal string, s *models.JournalSheet) error {
	verzije, err := verzijeListaDnevnika(ctx, tx, s.ID)
	if err != nil || len(verzije) == 0 {
		return err
	}
	slozen := sloziListDnevnika(append(verzije, verzijaListaDnevnika{cvor: r.rec.Cvor(), list: *s}))
	if vodostajiVerzije(slozen) == vodostajiVerzije(*s) {
		return nil
	}
	sada, err := listUTx(ctx, tx, s.ID)
	if err == nil {
		sada.UpdatedAt = s.UpdatedAt // sažimanje čuva samo različite verzije
		_, err = r.rec.RecordIn(ctx, tx, kanal, EntityJournalSheets, s.ID, sada)
	}
	return err
}
