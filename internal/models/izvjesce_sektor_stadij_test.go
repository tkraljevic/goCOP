package models

import (
	"encoding/json"
	"testing"
)

func TestSektorskoNajvisiStadij(t *testing.T) {
	for _, tc := range []struct {
		ime     string
		pregled SektorskiPregled
		zeljeno DefensePhase
	}{
		{
			ime:     "prazno izvješće",
			zeljeno: PhaseNormal,
		},
		{
			ime: "samo vodotoci",
			pregled: SektorskiPregled{
				Vodotoci: []VodotokUPregledu{
					{Vodotok: "Rijeka", Stadij: PhaseRegular},
					{Vodotok: "Potok", Stadij: PhasePrep},
				},
			},
			zeljeno: PhaseRegular,
		},
		{
			ime: "dionica bez vodotoka ima viši stadij od vodotoka",
			pregled: SektorskiPregled{
				Vodotoci: []VodotokUPregledu{
					{Vodotok: "Probna", Stadij: PhasePrep},
				},
				Podrucja: []PodrucjeUPregledu{
					{
						AreaID: 101,
						Naziv:  "BP 101",
						Dionice: []DionicaUPregledu{
							{Code: "P.101.1", Vodotok: "", Stadij: PhaseEmergency},
							{Code: "P.102.1", Vodotok: "Probna", Stadij: PhasePrep},
						},
					},
				},
			},
			zeljeno: PhaseEmergency,
		},
		{
			ime: "sve dionice bez vodotoka",
			pregled: SektorskiPregled{
				Podrucja: []PodrucjeUPregledu{
					{
						AreaID: 101,
						Dionice: []DionicaUPregledu{
							{Code: "P.101.1", Stadij: PhaseRegular},
						},
					},
				},
			},
			zeljeno: PhaseRegular,
		},
		{
			ime: "vodotok ima viši stadij od dionica",
			pregled: SektorskiPregled{
				Vodotoci: []VodotokUPregledu{
					{Vodotok: "Bistrica", Stadij: PhaseState},
				},
				Podrucja: []PodrucjeUPregledu{
					{
						AreaID: 101,
						Dionice: []DionicaUPregledu{
							{Code: "P.101.1", Stadij: PhasePrep},
						},
					},
				},
			},
			zeljeno: PhaseState,
		},
	} {
		t.Run(tc.ime, func(t *testing.T) {
			iz := SektorskoIzvjesce{
				Sadrzaj: SektorskiSadrzaj{Pregled: tc.pregled},
			}
			if dobiveno := iz.NajvisiStadij(); dobiveno != tc.zeljeno {
				t.Errorf("NajvisiStadij() = %q, očekivano %q", dobiveno, tc.zeljeno)
			}
		})
	}
}

func TestSektorskoNajvisiStadijSpremljeniJSON(t *testing.T) {
	raw := `{"id":"iz-1","sektor":"P","sadrzaj":{"pregled":{"podrucja":[{"area_id":101,"naziv":"BP 101","dionice":[{"code":"P.101.1","vodotok":"","stadij":"IZVANREDNA"}]}],"vodotoci":[{"vodotok":"Rijeka","stadij":"PRIPREMNO"}],"izvjesca":1}}}`
	var iz SektorskoIzvjesce
	if err := json.Unmarshal([]byte(raw), &iz); err != nil {
		t.Fatalf("otvaranje spremljenog izvješća: %v", err)
	}
	if got := iz.NajvisiStadij(); got != PhaseEmergency {
		t.Errorf("NajvisiStadij() = %q, očekivano %q", got, PhaseEmergency)
	}
}
