package desktop

import (
	"context"
	"fmt"
	"math/rand"
	"slices"
	"testing"
)

// This tests the candidate index, not detector performance or population
// accuracy. Keep generated vectors out of production code and test logs.
func BenchmarkPeopleIndex20K(b *testing.B) {
	const peopleCount = 1200
	source := rand.New(rand.NewSource(76))
	rows := make([]personMember, 20000)
	for i := range rows {
		name := fmt.Sprintf("P%04d", i%peopleCount)
		v := make([]byte, 128)
		if i < peopleCount {
			for j := range v {
				v[j] = byte(source.Intn(129) - 64)
			}
			rows[i].Name = name
			rows[i].Source = "手动"
		} else {
			for j, x := range rows[i%peopleCount].feature {
				v[j] = x + byte(source.Intn(31)-15)
			}
		}
		rows[i].feature = v
		rows[i].Digest = fmt.Sprint(i)
		rows[i].Path = rows[i].Digest
		rows[i].Key = "face/0"
	}
	b.ReportAllocs()
	b.ResetTimer()
	for n := 0; n < b.N; n++ {
		out := slices.Clone(rows)
		if err := groupPeople(context.Background(), out); err != nil {
			b.Fatal(err)
		}
		for i, p := range out {
			if p.Name != rows[i%peopleCount].Name {
				b.Fatalf("unmatched synthetic reference at %d", i)
			}
		}
	}
}
