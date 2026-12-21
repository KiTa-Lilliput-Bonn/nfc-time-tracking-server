package model

// ChildSickProfile: Angaben einer Person für den Kinderkrankentage-Anspruch, gültig ab Year
// bis zur nächsten Zeile.
type ChildSickProfile struct {
	UserID int `json:"user_id"`
	Year   int `json:"year"`
	// Children: Anzahl Kinder unter 12 Jahren (bzw. mit Behinderung), für die Anspruch besteht.
	Children     int  `json:"children"`
	SingleParent bool `json:"single_parent"`
}

// ChildSickRule: gesetzliche Werte ab FromYear (bis zur nächsten Regel).
type ChildSickRule struct {
	FromYear int `json:"from_year"`
	// DaysPerChild/MaxDays: je Elternteil.
	DaysPerChild float64 `json:"days_per_child"`
	MaxDays      float64 `json:"max_days"`
	// DaysPerChildSingle/MaxDaysSingle: Alleinerziehende.
	DaysPerChildSingle float64 `json:"days_per_child_single"`
	MaxDaysSingle      float64 `json:"max_days_single"`
}

// ChildSickBalance: Kinderkrankentage eines Kalenderjahres.
type ChildSickBalance struct {
	Year         int  `json:"year"`
	Children     int  `json:"children"`
	SingleParent bool `json:"single_parent"`
	// ProfileYear: Jahr, ab dem die Angaben gelten (0 = keine Angaben).
	ProfileYear int           `json:"profile_year"`
	Rule        ChildSickRule `json:"rule"`
	Entitlement float64       `json:"entitlement"`
	Taken       float64       `json:"taken"`
	Remaining   float64       `json:"remaining"`
	Dates       []string      `json:"dates"`
}
