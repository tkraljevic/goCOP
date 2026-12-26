package prognoza

import (
	"context"
	"slices"
	"time"

	"gocop/internal/models"
	"gocop/internal/skok"
)

// SudSkoka kaže koje vodostaje letve pravilo skoka ne pušta u prognozu.
// Pravilo od više očitanja istog sata gleda samo jedno, a letva ih zna imati
// iz dva izvora. O ostalima se sudi prema istim prihvaćenim razinama: ni
// dobra dojava ne ispada iz arhive zato što je druga bila kriva, ni kriva ne
// ostaje zato što je druga bila dobra.
type SudSkoka struct {
	prag, granica float64
	kota          bool              // vodostaj letve je kota akumulacije
	izbaceni      map[int64]float64 // vodostaji koje pravilo ne uzima, po satu
	redom         []int64           // sati s prihvaćenim vodostajem, redom
	prihvaceni    []skok.Tocka      // njihovi vodostaji
}

// Skokovi daju sud o vodostajima letve od od do do po pravilu skoka
// (bezSkokova): lažan skok, vrijednost iznad gornje granice letve, očitanja
// poslije ispada dok se uređaj ne smiri i vrijednost koja još čeka iduće
// očitanje. Po njemu svježa arhiva takva očitanja izdvaja iz arhive, pa isto
// pravilo ne stoji na dva mjesta. Skok se mjeri od zadnje dobre razine prije
// razdoblja, koliko god bila stara (satiSUvodom), pa se odluka o satu ne
// mijenja samo zato što je prošlo vrijeme.
func (s *Sito) Skokovi(ctx context.Context, letva string, od, do time.Time) (*SudSkoka, error) {
	mjere, err := s.mjere(ctx, letva)
	if err != nil {
		return nil, err
	}
	sati, err := s.satiSUvodom(ctx, letva, od, do, mjere)
	if err != nil {
		return nil, err
	}
	sud := &SudSkoka{prag: mjere.Prag, granica: mjere.Granica.Najvise(), kota: models.JeLetvaAkumulacijeHEP(letva), izbaceni: map[int64]float64{}}
	redom, tocke := tockeSirovih(sati, sud.kota)
	izbaciSkokove(ctx, letva, sati, mjere)
	for i, sat := range redom {
		// sat izbačenog uređaja zna pripasti ručnom očitanju (izbaciUredjaj)
		if o, ostao := sati[sat]; !ostao || o.rucno != tocke[i].Stalna {
			sud.izbaceni[sat] = tocke[i].Cm
		}
	}
	// među prihvaćenima je i ručno očitanje kojem je sat tako pripao
	sud.redom, sud.prihvaceni = tockeSirovih(sati, sud.kota)
	return sud, nil
}

// Odbacuje javlja ne uzima li pravilo vodostaj cm koji je izvor letve javio
// za trenutak kad. Vodostaj izvan raspona letve pravilo ne mjeri. U satu
// koji vodi ručno očitanje odbacuje se samo vrijednost iznad gornje granice
// letve: uređaj se od ručnog smije razlikovati, a to rješava ispravak.
func (s *SudSkoka) Odbacuje(kad time.Time, cm float64) bool {
	if !models.VodostajURasponu(cm, s.kota) {
		return false
	}
	sat := satOcitanja(kad.Unix())
	if x, izbacen := s.izbaceni[sat]; izbacen && x == cm {
		return true
	}
	i, ima := slices.BinarySearch(s.redom, sat)
	if ima && s.prihvaceni[i].Stalna {
		return cm > s.granica
	}
	return s.odbacenUmjesto(i, ima, skok.Tocka{Kad: time.Unix(sat*3600, 0).UTC(), Cm: cm})
}

// odbacenUmjesto javlja bi li pravilo odbacilo točku t da je u svojem satu
// uzeta ona. Mjesto joj je i među prihvaćenima, a ima kaže da na njemu već
// stoji očitanje istog sata, koje t tada zamijeni; istoj vrijednosti je već
// presuđeno. Razina prije nje je već
// prihvaćena, pa je stalna: od nje se samo mjeri.
func (s *SudSkoka) odbacenUmjesto(i int, ima bool, t skok.Tocka) bool {
	iza := i
	if ima {
		if s.prihvaceni[i].Cm == t.Cm {
			return false
		}
		iza++
	}
	var niz []skok.Tocka
	if i > 0 {
		niz = append(niz, skok.Tocka{Kad: s.prihvaceni[i-1].Kad, Cm: s.prihvaceni[i-1].Cm, Stalna: true})
	}
	mjesto := len(niz)
	niz = append(append(niz, t), s.prihvaceni[iza:]...)
	return !ulaziUPrognozu(skok.ProcijeniDoSmirenja(niz, s.prag, s.granica)[mjesto], t.Kad)
}
