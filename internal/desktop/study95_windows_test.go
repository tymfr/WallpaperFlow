package desktop

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"photo-rotator/internal/culling"
	"photo-rotator/internal/photolab"
)

func TestCull95PurposeAndGroups(t *testing.T) {
	privateTest(t)
	paths := journalFixtures(t, 0)
	u := &cullStudio{book: cullBook{Weights: culling.Default(), Marks: map[string]int{}}}
	for i, size := range [][2]int{{1920, 1080}, {1080, 1920}, {1080, 1920}, {100, 200}, {3600, 2400}, {3100, 2000}} {
		s := culling.Shot{Path: paths[i%len(paths)], Digest: fmt.Sprintf("%064x", i+1), Parts: [7]int{80, 80, 80, 80, 70, -1, -1}}
		if i == 2 {
			s.Digest = u.set.shots[1].Digest
		}
		u.set.shots = append(u.set.shots, s)
		u.set.info = append(u.set.info, cullInfo{key: cullMarkKey(s), width: size[0], height: size[1], evidence: cullEvidence{landscape: -1, portrait: -1}})
	}
	u.set.groups = []culling.Group{{Indices: []int{0, 1, 2, 3, 4, 5}}}
	for i := 1; i < len(cullPurposes); i++ {
		u.purpose = i
		if !u.weights95().Valid() {
			t.Fatal(i)
		}
		u.rank95()
		idx := u.set.groups[0].Suggested
		if i == purposeDesktop && idx != 0 || i == purposePhone && (idx != 1 && idx != 2) || i == purposePrint && idx != 4 {
			t.Fatal("fit", i, idx)
		}
	}
	u.book.Marks[u.set.info[0].key] = cullReject
	u.set.shots[3].Veto = true
	picks := u.groupPicks(u.set.groups[0], 3)
	if len(picks) != 3 || picks[0] != 4 || picks[1] != 5 || !strings.Contains(u.diagnostic95(4, ""), "待人工复核") {
		t.Fatal(picks)
	}
	if err := u.savePicks(picks); err != nil {
		t.Fatal(err)
	}
	b, err := readCullBook()
	if err != nil || len(b.Marks) != 4 || b.Marks[u.set.info[0].key] != cullReject {
		t.Fatal("marks", err)
	}
	if len(u.groupPicks(u.set.groups[0], 0)) != 2 {
		t.Fatal("manual choices overwritten")
	}
}
func TestCull95Crop(t *testing.T) {
	v := photolab.Vision{Left: 0, Top: .1, Bottom: .9, Right: .5, Confidence: .5}
	if cropRetention(v, 2, 1) != 50 || cropRetention(v, 1, 1) != 100 {
		t.Fatal("bad crop")
	}
	v.Confidence = .1
	if cropRetention(v, 2, 1) != -1 {
		t.Fatal("guess")
	}
}
func TestStudy95MonthReview(t *testing.T) {
	privateTest(t)
	p := inspirationProject{}
	for i, d := range []string{"2025:02:01 11:31:22", "2025-02-01", "2025-02-14", "2025-02-29", "2024-12-01", "2025-06-05"} {
		p.Shots = append(p.Shots, inspirationShot{Path: fmt.Sprintf("test%d.jpg", i), Digest: fmt.Sprint(i), Captured: d, Own: i != 5, Focal: 35})
	}
	m, missing := researchMonths(studyBook{Projects: []inspirationProject{p, p}})
	if missing != 1 || len(m) != 2 || m[0].month != "2025-02" || m[0].count != 3 || len(m[0].days) != 2 || m[0].summary(3) != "35 mm  3/3" || m[0].totals[4] != 0 {
		t.Fatal(m, missing)
	}
}
func TestStudy95ReportIntegration(t *testing.T) {
	privateTest(t)
	s := photoService{ctx: context.Background(), summaries: map[string]photoSample{}}
	for i, n := range []int{91, 95, 90, 0} {
		k := fmt.Sprint(i)
		row := photoSample{Digest: k, Light: "左侧较亮"}
		if n != 95 {
			row.EXIF.Focal = 50
		}
		s.summaries[k] = row
		s.rows = append(s.rows, photoMember{path: k + ".jpg", digest: k, liked: true, score: n})
	}
	s.makeReport()
	r := s.report.personal95
	n, txt := r.summary(4)
	if r.n != 2 || n != 1 || !strings.Contains(txt, "50 mm") || researchLikes(s.report).n != 4 || len(r.paths) != 2 {
		t.Fatal(n, txt, r.n)
	}
	if n, _ := r.summary(5); n != 0 {
		t.Fatal("missing aperture counted")
	}
	if !strings.Contains(strings.Join(singleResearch95(photoRecord{}, ""), ""), "未记录") {
		t.Fatal("invented metadata")
	}
}
