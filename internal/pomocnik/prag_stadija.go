package pomocnik

import "gocop/internal/models"

// pragStadija je prag letve riječima („prag redovne obrane”); sam naziv
// stadija („Redovna obrana”) stoji samo uz proglašenu obranu
func pragStadija(f models.DefensePhase) string {
	switch f {
	case models.PhasePrep:
		return "prag pripremnog stanja"
	case models.PhaseRegular:
		return "prag redovne obrane"
	case models.PhaseEmergency:
		return "prag izvanredne obrane"
	case models.PhaseState:
		return "prag izvanrednog stanja"
	}
	return ""
}
