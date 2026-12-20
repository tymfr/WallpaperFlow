package vision

import "testing"

func TestScenePredicates(t *testing.T) {
	q := Parse("找出所有穿白色衣服、在草地上拍摄的人像")
	if !q.Active() || !q.Matches(0, false, []string{"白衣"}, []string{"草坪"}) || q.Matches(0, false, nil, []string{"白衣"}) {
		t.Fatal(q)
	}
	q = Parse("我喜欢但半年没有展示过的85 MM 侧逆光人像")
	if !q.Unseen || q.LikeCurrent || !q.Liked || !q.Matches(85, true, nil, []string{"逆光"}) || q.Matches(85, false, nil, []string{"逆光"}) || q.Matches(0, true, nil, []string{"逆光"}) || q.Matches(50, true, nil, []string{"逆光"}) {
		t.Fatal(q)
	}
	if !Parse("找出类似当前壁纸的照片").LikeCurrent || Parse("8毫米").Focal != 8 || Parse("我可能喜欢").Liked || Parse("0mm").Matches(0, false, nil, nil) {
		t.Fatal("intent")
	}
}

func TestModelAdvice(t *testing.T) {
	for _, s := range []struct {
		n         int
		available uint64
		want      int
	}{{2, 8 << 30, Light}, {8, 1 << 30, Light}, {4, 2 << 30, Standard}, {16, 8 << 30, Auto}} {
		if Recommend(s.n, s.available) != s.want {
			t.Fatal(s)
		}
	}
	if Support(.205) != "中" || Support(.26) != "强" || Support(0) != "弱" {
		t.Fatal("evidence threshold")
	}
}
