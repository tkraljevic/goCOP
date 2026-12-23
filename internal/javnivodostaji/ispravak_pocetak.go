package javnivodostaji

// Odakle plan ispravka kreće (Odluke (23. 12. 2026.)).
//
// Prije prvog ručnog u rasponu vrijedi ispravak koji nose očitanja upisana
// prije njega. Kad je to ručno poništeno (obrisano, nepouzdano ili iz kvara),
// ta očitanja mogu nositi baš njegov ispravak: poslije rupe u javljanju
// uređaja ispravak vrijedi i unatrag, od početka rupe. Zato plan tada kreće
// od prve duge rupe između zadnjeg valjanog ručnog i poništenog. Ne gleda se
// ima li ovo računalo dokaz da je rupa bila ispad, da i ono koje ga nema
// krene od istog.
//
// Valjano ručno poslije poništenog moglo je dati ispravak odmah, jer je prvo
// poslije ispada. Dok je poništeno u rasponu, čita se dovoljno staro da se
// taj ispad i dalje vidi, inače bi se ispravak vratio na onaj prije ispada
// čim ispad izađe iz raspona.

import (
	"slices"
	"time"

	"gocop/internal/models"
)

// uvidUnatrag je koliko se prije poništenog ručnog čitaju upisana očitanja
// kad prije njega nema valjanog: koliko se unatrag inače najviše vidi, dva
// raspona ispravka i dva dana koja izvor drži.
const uvidUnatrag = 2*rasponIspravka + 48*time.Hour

// prvoURasponu je mjesto prvog ručnog očitanja od trenutka pocetak nadalje;
// rucna su redom vremena.
func prvoURasponu(rucna []models.UpisanoOcitanje, pocetak time.Time) int {
	i, _ := slices.BinarySearchFunc(rucna, pocetak, func(o models.UpisanoOcitanje, t time.Time) int { return o.Kad.Compare(t) })
	return i
}

// zadnjeKad je kad je bilo zadnje od očitanja poredanih po vremenu; nulto
// vrijeme kad ih nema.
func zadnjeKad(o []models.UpisanoOcitanje) time.Time {
	if len(o) == 0 {
		return time.Time{}
	}
	return o[len(o)-1].Kad
}

// prvoRucno je prvo ručno očitanje poslije trenutka prije, i ono koje više ne
// vrijedi. Kad su u istom trenutku dva, vraća ono koje vrijedi.
func prvoRucno(upisana []models.UpisanoOcitanje, prije time.Time) (prvo models.UpisanoOcitanje, ima bool) {
	for _, o := range upisana {
		if o.Rucno && o.Kad.After(prije) && (!ima || imaPrednost(o, prvo)) {
			prvo, ima = o, true
		}
	}
	return prvo, ima
}

// imaPrednost javlja je li ručno a ranije od b, ili iz istog trenutka, a
// vrijedi.
func imaPrednost(a, b models.UpisanoOcitanje) bool {
	return a.Kad.Before(b.Kad) || a.Kad.Equal(b.Kad) && !a.Ponisteno
}

// odKadaIznova je od kada plan računa ispravak iznova: od prvog ručnog iza
// ranijih (onih prije početka raspona), a kad je ono poništeno, od prve duge
// rupe u javljanju uređaja pred njim. Očitanja prije toga nose ispravak koji
// je tada vrijedio. Nulto vrijeme kad ručnog nema.
func odKadaIznova(upisana, ranija []models.UpisanoOcitanje, uredjaj []time.Time) (od time.Time, ponisteno bool) {
	zadnje := zadnjeKad(ranija)
	prvo, ima := prvoRucno(upisana, zadnje)
	if !ima || !prvo.Ponisteno {
		return prvo.Kad, false
	}
	if _, rupa := stanjeIzmedju(uredjaj, zadnje, prvo.Kad, nil); !rupa.IsZero() {
		// zadnje očitanje prije rupe još nosi raniji ispravak
		return rupa.Add(1), true
	}
	return prvo.Kad, true
}

// prijePonistenog je od kada treba čitati upisana očitanja i od kojeg ručnog
// plan treba krenuti da se zna ispravak prije poništenog ručnog. Bez valjanog
// ručnog prije njega čita se uvidUnatrag. Kad između zadnjeg valjanog i
// poništenog nema očitanja koje sigurno nosi ispravak valjanog (sva su iz
// kvara ili poslije rupe), plan kreće od tog valjanog, pa se čita i ručno
// prije njega, koje ga potvrđuje. Inače ostaje kako jest.
func (z ulazIspravka) prijePonistenog(podrijetlo string, od time.Time, umjeri func(int) int) (citaj, pocetak time.Time) {
	upisana := izvanKvara(z.kvar, z.upisana, nil, podrijetlo, umjeri)
	rucna, preuzeta := razvrstajUpisana(upisana, podrijetlo)
	ranija := rucna[:prvoURasponu(rucna, z.pocetak)]
	iznova, ponisteno := odKadaIznova(upisana, ranija, vremenaUredjaja(nil, upisana, podrijetlo))
	if !ponisteno {
		return od, z.pocetak
	}
	zadnje := zadnjeKad(ranija)
	if zadnje.IsZero() {
		prvo, _ := prvoRucno(upisana, z.pocetak.Add(-1))
		return ranije(od, prvo.Kad.Add(-uvidUnatrag)), z.pocetak
	}
	if nosiIspravak(preuzeta, zadnje, iznova) {
		return od, z.pocetak
	}
	return ranije(od, zadnje), zadnje
}

// nosiIspravak javlja ima li poslije trenutka od, a prije trenutka do i
// prvog kvara, preuzetog očitanja: ono nosi ispravak koji je dalo ručno iz
// trenutka od.
func nosiIspravak(preuzeta []models.UpisanoOcitanje, od, do time.Time) bool {
	i := slices.IndexFunc(preuzeta, func(o models.UpisanoOcitanje) bool { return o.Kad.After(od) })
	return i >= 0 && !preuzeta[i].UKvaru && preuzeta[i].Kad.Before(do)
}
