package main

import (
	"errors"
	"fmt"
	"io"
	"log"
	"os"

	"gocop/internal/db"
	"gocop/internal/peers"
	"gocop/internal/service"
)

// ponistiLozinkuSKonzole je naredba -ponisti-lozinku: otvori postojeću bazu
// čvora, poništi lozinku računa i ispiše privremenu lozinku jednom, na
// izlaz. Web poslužitelj, razmjena i popravci pri pokretanju se ne diraju,
// pa radi i dok čvor radi (ista baza, WAL). Greške i trag idu u dnevnik;
// vraća izlazni kod programa.
func ponistiLozinkuSKonzole(dbPath, cvor, protokol, ime string, aktiviraj bool, izlaz io.Writer) int {
	// Kriva putanja ne smije stvoriti praznu bazu: OpenDB bi je napravio
	if _, err := os.Stat(dbPath); err != nil {
		if errors.Is(err, os.ErrNotExist) {
			log.Printf("Oporavak lozinke: baze nema na %s — zadaj -config i -db kao pri pokretanju čvora", dbPath)
		} else {
			log.Printf("Oporavak lozinke: baza %s se ne može otvoriti: %v", dbPath, err)
		}
		return 1
	}
	database, err := db.OpenDB(dbPath)
	if err != nil {
		log.Printf("Oporavak lozinke: %v", err)
		return 1
	}
	defer database.Close()

	// Verzija u knjizi potpisuje se ključem čvora uz bazu (Odluke
	// (26. 11. 2026.), 8); bez njega ide bez potpisa, uz zapis u dnevniku
	potpis, err := peers.PotpisnikIzDatoteke(dbPath, protokol)
	if err != nil {
		log.Printf("Oporavak lozinke: ključ čvora: %v", err)
		return 1
	}
	if potpis == nil {
		log.Printf("Oporavak lozinke: uz bazu nema ključa čvora, pa verzija u knjizi ide bez potpisa")
	}
	ishod, err := service.PonistiLozinkuNaCvoru(database, cvor, potpis, ime, aktiviraj)
	if ishod != nil {
		ispisiPonistenje(izlaz, ishod, cvor)
		if potpis == nil {
			ispisiBezKljuca(izlaz)
		}
	}
	if err != nil {
		log.Printf("Oporavak lozinke: %v", err)
		return 1
	}
	return 0
}

// ispisiBezKljuca upozori na konzoli da je lozinka poništena bez ključa
// računala, pa je druga računala možda ne prime
func ispisiBezKljuca(w io.Writer) {
	_, _ = fmt.Fprintf(w, "\nUPOZORENJE: uz bazu nema datoteke %s, ključa ovog računala. Nova lozinka\n", peers.KeyFileName) // ispis na konzolu; neuspio ispis ne mijenja poništenje
	_, _ = fmt.Fprintln(w, "vrijedi ovdje, ali je druga računala možda neće primiti. Vrati tu datoteku uz")                  // ispis na konzolu; neuspio ispis ne mijenja poništenje
	_, _ = fmt.Fprintln(w, "bazu i ponovno pokreni program.")                                                                // ispis na konzolu; neuspio ispis ne mijenja poništenje
}

// ispisiPonistenje ispisuje privremenu lozinku s uputom i upozorenjima;
// ishod nosi što je od poništenja stvarno obavljeno
func ispisiPonistenje(w io.Writer, p *service.PonistenjeSKonzole, cvor string) {
	u := p.Korisnik
	_, _ = fmt.Fprintf(w, "Lozinka računa %s (%s) poništena je na računalu %s.\n\n", u.Username, u.FullName, cvor) // ispis na konzolu; neuspio ispis ne mijenja poništenje
	fmt.Fprintf(w, "    Privremena lozinka:  %s\n\n", p.Lozinka)
	_, _ = fmt.Fprintln(w, "Prepiši je sada: nigdje nije zapisana i više se neće pokazati.") // ispis na konzolu; neuspio ispis ne mijenja poništenje
	_, _ = fmt.Fprintln(w, "Pri prvoj prijavi program traži da postaviš svoju lozinku.")     // ispis na konzolu; neuspio ispis ne mijenja poništenje
	if p.Opozvano {
		_, _ = fmt.Fprintln(w, "Na ovom računalu ugašene su otvorene prijave, zapamćena računala, prijave koje") // ispis na konzolu; neuspio ispis ne mijenja poništenje
		fmt.Fprintln(w, "čekaju PIN i privremeni kodovi tog računa; rezervni kodovi ostaju.")
	}
	if p.KljucUklonjen {
		fmt.Fprintln(w, "Osobni potpisni ključ bio je zaključan starom lozinkom pa je uklonjen; već")
		_, _ = fmt.Fprintln(w, "potpisani dokumenti ostaju provjerljivi. Nakon promjene lozinke napravi novi") // ispis na konzolu; neuspio ispis ne mijenja poništenje
		fmt.Fprintln(w, "ključ u profilu.")
	}
	if p.SanducicObrisan {
		fmt.Fprintln(w, "Spremljena lozinka e-pošte (Profil › E-pošta za slanje akata) obrisana je s")
		_, _ = fmt.Fprintln(w, "ovog računala; upiši je ponovno.") // ispis na konzolu; neuspio ispis ne mijenja poništenje
	}
	fmt.Fprintln(w, "Iz lokalne mreže dovoljna je lozinka, a izvana uz uključen PIN treba i PIN ili kod.")
	if p.Aktiviran {
		fmt.Fprintln(w, "\nRačun je bio isključen i sada je uključen (-aktiviraj).")
		if p.AdresaZauzeta != "" {
			fmt.Fprintf(w, "UPOZORENJE: adresu e-pošte %s ima i drugi aktivni račun. Kroz program se\n", p.AdresaZauzeta)
			fmt.Fprintln(w, "takav račun ne bi uključio; zajednička adresa gasi PIN objema osobama.")
			_, _ = fmt.Fprintln(w, "Upiši jednome od njih drugu adresu (Administracija › Djelatnici).") // ispis na konzolu; neuspio ispis ne mijenja poništenje
		}
	} else if !u.IsActive {
		fmt.Fprintln(w, "\nUPOZORENJE: račun je isključen. Lozinka je postavljena, ali prijava ne")
		_, _ = fmt.Fprintln(w, "prolazi dok ga administrator ne uključi; s konzole: ponovi uz -aktiviraj.") // ispis na konzolu; neuspio ispis ne mijenja poništenje
	}
	if !u.IsGlobalAdmin {
		fmt.Fprintln(w, "\nNapomena: ovaj račun nije globalni administrator.")
	}
}
