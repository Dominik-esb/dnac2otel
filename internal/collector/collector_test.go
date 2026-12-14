package collector

import "testing"

func f(v float64) *float64 { return &v }

func TestSiteAtDepth(t *testing.T) {
	cases := map[string]struct {
		in    string
		depth int
		want  string
	}{
		"truncate": {"Global/EMEA/DE/Site-A/Floor-1", 3, "Global/EMEA/DE"},
		"short":    {"Global/EMEA", 3, "Global/EMEA"},
		"full":     {"Global/EMEA/DE/Site-A", 0, "Global/EMEA/DE/Site-A"},
		"slashes":  {"/Global/EMEA/", 1, "Global"},
		"empty":    {"", 3, "unassigned"},
	}
	for name, c := range cases {
		if got := SiteAtDepth(c.in, c.depth); got != c.want {
			t.Errorf("%s: got %q want %q", name, got, c.want)
		}
	}
}

func TestBand(t *testing.T) {
	for in, want := range map[string]string{
		"2.4GHZ": "2.4GHz", "2.4 GHz": "2.4GHz", "5GHZ": "5GHz", "5 GHz": "5GHz", "6GHZ": "6GHz",
		"6 GHz": "6GHz", "": "none", "60GHz?": "6GHz", "foo": "other",
	} {
		if got := Band(in); got != want {
			t.Errorf("Band(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestHealthBucket(t *testing.T) {
	for _, c := range []struct {
		in   *float64
		want string
	}{{nil, "no_data"}, {f(0), "no_data"}, {f(-1), "no_data"}, {f(1), "poor"}, {f(3), "poor"}, {f(4), "fair"}, {f(7), "fair"}, {f(8), "good"}, {f(10), "good"}} {
		if got := HealthBucket(c.in); got != c.want {
			t.Errorf("HealthBucket(%v) = %q, want %q", c.in, got, c.want)
		}
	}
}

func TestTopN(t *testing.T) {
	m := TopN(map[string]int{"a": 5, "b": 3, "c": 3, "d": 1}, 2)
	if m("a") != "a" || m("b") != "b" || m("c") != "other" || m("d") != "other" || m("zzz") != "other" {
		t.Fatal("unexpected TopN mapping")
	}
	all := TopN(map[string]int{"a": 1, "b": 1}, 0)
	if all("a") != "a" || all("b") != "b" {
		t.Fatal("n=0 should keep everything")
	}
}

func TestLabel(t *testing.T) {
	if Label("Switches and Hubs") != "switches_and_hubs" || Label("") != "unknown" || Label("BORDER ROUTER") != "border_router" {
		t.Fatal("unexpected label normalisation")
	}
}
