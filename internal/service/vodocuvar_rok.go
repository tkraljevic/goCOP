package service

import (
	"fmt"
	"time"

	"gocop/internal/models"
)

// Rok za listove prošle godine (Odluke (23. 12. 2026.)): dnevni list iz
// prosinca smije se spremiti, dopuniti i predati do 15. siječnja iduće
// godine, uključujući taj dan, po hrvatskom vremenu. Vrijedi samo za listove
// koji već postoje; novi list za prošlu godinu ne otvara se ni u roku.
// Obrazac otvoren 31. prosinca, a prvi put spremljen poslije ponoći, nije
// novi list: otvoren je na svoj dan (pripremiZaSpremanje), pa vrijedi isti
// rok. Rok vrijedi i za prijave s terena koje su napisane u godini događaja, a
// nisu objavljene. Rok se gleda po godini lista, pa vrijedi i za ranije nepredane
// listove iste godine. Od 16. siječnja knjiga je zaključena. Parafa i ovjera
// predanih listova rok nemaju.
//
// Broj lista i kanal razmjene idu po danu lista, pa list predan u siječnju
// ostaje u knjizi svoje godine.

// rokDanSijecnja je zadnji dan u siječnju do kojeg se predaju listovi prošle
// godine
const rokDanSijecnja = 15

// RokKnjige je zadnji dan do kojeg se predaju listovi iz knjige te godine
func RokKnjige(godina int) time.Time {
	return time.Date(godina+1, time.January, rokDanSijecnja, 0, 0, 0, 0, models.Zagreb)
}

// RokKnjigeTekst je RokKnjige kako se piše korisniku, npr. „15. siječnja 2027.”
func RokKnjigeTekst(godina int) string {
	return fmt.Sprintf("%d. siječnja %d.", rokDanSijecnja, godina+1)
}

// Arhivirana javlja je li knjiga te godine zaključena, po satu servisa: od
// 00:00 dana iza roka (RokKnjige)
func (s *VodocuvarService) Arhivirana(godina int) bool {
	return danProsao(RokKnjige(godina), s.sada())
}

// ProslaUPredaji javlja je li to prošla godina čiji se listovi još smiju
// predati: godina je istekla, a rok nije
func (s *VodocuvarService) ProslaUPredaji(godina int) bool {
	return godina < s.tekucaGodina() && !s.Arhivirana(godina)
}

// tekucaGodina je godina po satu servisa i hrvatskom vremenu
func (s *VodocuvarService) tekucaGodina() int {
	return s.sada().In(models.Zagreb).Year()
}

// godineZaPredaju su godine iz kojih se listovi još predaju: tekuća, a do
// roka i prošla, redom
func (s *VodocuvarService) godineZaPredaju() []int {
	g := s.tekucaGodina()
	if s.ProslaUPredaji(g - 1) {
		return []int{g - 1, g}
	}
	return []int{g}
}

// provjeriKnjigu odbija upis u zaključenu knjigu godine kojoj dan pripada;
// sto je što se zato nije dogodilo, npr. „list nije spremljen”
func (s *VodocuvarService) provjeriKnjigu(dan time.Time, sto string) error {
	godina := dan.In(models.Zagreb).Year()
	if !s.Arhivirana(godina) {
		return nil
	}
	return fmt.Errorf("%s: knjiga za %d. zaključena je nakon %s i u nju se više ne upisuje", sto, godina, RokKnjigeTekst(godina))
}

// ObjavaDo je rok do kojeg vodočuvar nacrt prijave iz prošle godine još smije
// objaviti, kako se piše korisniku; prazno za prijavu iz tekuće godine i za
// prijavu koja se više ne može objaviti
func (s *PrijavaService) ObjavaDo(p *models.PrijavaSTerena) string {
	godina := p.Datum.In(models.Zagreb).Year()
	if p.Objavljena() || !s.vodocuvar.ProslaUPredaji(godina) || s.ProvjeriRokObjave(p, "") != nil {
		return ""
	}
	return RokKnjigeTekst(godina)
}

// RazlogBezObjave kaže zašto se nacrt ne može objaviti, kao cijela rečenica
// za stranicu prijave i istim riječima kao greška pri objavi; prazno kad se
// može objaviti i za već objavljenu prijavu
func (s *PrijavaService) RazlogBezObjave(p *models.PrijavaSTerena) string {
	if p.Objavljena() {
		return ""
	}
	if err := s.ProvjeriRokObjave(p, "Prijava se ne može objaviti"); err != nil {
		return err.Error() + "."
	}
	return ""
}

// ProvjeriRokObjave odbija objavu prijave s terena iz zaključene godine, a u
// siječnju i prijavu o događaju iz prošle godine koja je napisana tek poslije
// Nove godine: rok vrijedi samo za prijave koje su već bile napisane. Greška
// počinje onim što se zato ne događa (sto), npr. „prijava nije objavljena”.
func (s *PrijavaService) ProvjeriRokObjave(p *models.PrijavaSTerena, sto string) error {
	if err := s.vodocuvar.provjeriKnjigu(p.Datum, sto); err != nil {
		return err
	}
	godina := p.Datum.In(models.Zagreb).Year()
	if napisana := p.CreatedAt.In(models.Zagreb).Year(); napisana > godina {
		return fmt.Errorf("%s: događaj je iz %d., a prijava je napisana tek %d. Do %d. siječnja objavljuju se samo prijave napisane u godini događaja", sto, godina, napisana, rokDanSijecnja)
	}
	return nil
}
