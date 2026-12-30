package bulk

import "testing"

func TestThePhraseCarriesTheCount(t *testing.T) {
	if Phrase(DeleteAll, 12) != "DELETE 12" {
		t.Fatal(Phrase(DeleteAll, 12))
	}
	if !Confirmed(DeleteAll, 12, "  delete   12 ") || Confirmed(DeleteAll, 12, "DELETE 13") || Confirmed(DeleteAll, 12, "") || Confirmed("nope", 1, "x") {
		t.Fatal("confirmation rules")
	}
}
