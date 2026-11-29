package profile

import (
	"errors"
	"sync"
	"testing"
)

// formLabels are the labels of the fields of every form: a problem names its field by one of them.
var formLabels = sync.OnceValue(func() map[string]bool {
	labels := map[string]bool{}
	for _, form := range Forms() {
		for _, f := range form.Fields {
			labels[f.Label] = true
		}
	}
	return labels
})

// checkProblem fails unless err is a Problem with a reason whose field, if it names one, is a field of the forms.
func checkProblem(t *testing.T, name string, err error) {
	t.Helper()
	var problem *Problem
	switch {
	case !errors.As(err, &problem):
		t.Errorf("%s: %v is no Problem", name, err)
	case problem.Reason == "":
		t.Errorf("%s: %q has no reason", name, problem.Text)
	case problem.Field != "" && !formLabels()[problem.Field]:
		t.Errorf("%s: %q names the field %q, which no form has", name, problem.Text, problem.Field)
	}
}

func TestProblem(t *testing.T) {
	p := Profile{Type: TypeOpenVPN, Server: "v.example.com", ServerPort: 1194, OpenVPN: &OpenVPN{CA: testCA, ControlWrap: OpenVPNControlWrap{Type: "tls_crypt"}}}
	err := p.Validate()
	want := Problem{Reason: ProblemMissing, Field: "openvpn.wrapKey", Text: "the key of the control channel protection is missing"}
	if got := ProblemOf(err); got.Reason != want.Reason || got.Field != want.Field || got.Value != "" || err.Error() != want.Text {
		t.Errorf("a protection without its key: %+v, want %+v", got, want)
	}

	p.OpenVPN.ControlWrap = OpenVPNControlWrap{}
	p.OpenVPN.Compression = "lzo"
	err = p.Validate()
	if got := ProblemOf(err); got.Reason != ProblemUnsupportedValue || got.Field != "openvpn.compression" || got.Value != "lzo" || !errors.Is(err, ErrUnsupported) {
		t.Errorf("a compression sing-box does not run: %+v", got)
	}

	if got := ProblemOf(errors.New("broken")); got.Reason != "" || got.Text != "broken" {
		t.Errorf("an error that is no Problem: %+v", got)
	}
}
