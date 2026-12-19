package controllers

import (
	"strings"
	"testing"

	commonModels "cloudhouse/backend/common/models"
)

// The long Terms & Conditions print only when asked for, only under KML, and in the language of the bond.
func TestBondLongTerms(t *testing.T) {
	const enMark, mlMark = "Gold release timing", "Gold Release Timing"
	cases := []struct {
		policy, lang string
		long         bool
		wantTerms    bool
		wantText     string
	}{
		{commonModels.PolicyKML, BondLangEnglish, false, false, ""},
		{commonModels.PolicyKML, BondLangMalayalam, false, false, ""},
		{commonModels.PolicyKML, BondLangEnglish, true, true, "before 10:00 AM"},
		{commonModels.PolicyKML, BondLangMalayalam, true, true, "രാവിലെ 10:00 മണിക്ക് മുൻപായി"},
		{commonModels.PolicyGML, BondLangEnglish, true, false, ""},
		{commonModels.PolicyTML, BondLangEnglish, true, false, ""},
	}
	for _, c := range cases {
		d := BondData{LoanNumber: "LN-1", CustomerName: "Asha", Policy: c.policy, LongTerms: c.long, Day: 1, Month: "March", Year: 2026}
		html, err := renderBondHTML(d, c.lang)
		if err != nil {
			t.Fatalf("%s/%s long=%v: %v", c.policy, c.lang, c.long, err)
		}
		has := strings.Contains(html, mlMark)
		if has != c.wantTerms {
			t.Errorf("%s/%s long=%v: terms present=%v, want %v", c.policy, c.lang, c.long, has, c.wantTerms)
		}
		if c.wantText != "" && !strings.Contains(html, c.wantText) {
			t.Errorf("%s/%s: missing %q", c.policy, c.lang, c.wantText)
		}
		if c.lang == BondLangMalayalam && c.wantTerms && strings.Contains(html, "Margin Call") == false {
			t.Errorf("malayalam terms must carry their English labels")
		}
		if c.lang == BondLangEnglish && c.wantTerms && strings.Contains(html, "വായ്പ") {
			t.Errorf("english bond must not carry Malayalam terms")
		}
	}
	_ = enMark
}
