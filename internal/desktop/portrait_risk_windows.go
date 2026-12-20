package desktop

import (
	"encoding/binary"
	"image"
	"io"
	"os"
	"regexp"
	"strings"
	"sync/atomic"
)

const (
	riskID = 1 << iota
	riskCard
	riskBill
	riskChat
	riskWork
	riskQR
	riskPersonal
	riskGPS
)

var riskTitles = []string{"证件", "银行卡", "票据", "聊天截图", "工作文档", "二维码", "家庭与私人生活", "含 GPS 位置"}
var sensitiveFlags atomic.Pointer[map[string]int]

func sensitivePending(digest string) bool {
	m := sensitiveFlags.Load()
	return digest != "" && m != nil && (*m)[digest] != 0
}

var sensitiveDigits = regexp.MustCompile("[0-9]{13,19}[Xx]?")

func sensitiveText(text string) int {
	s := strings.NewReplacer(" ", "", "-", "", "_", "", "\t", "").Replace(strings.ToLower(text))
	flags := 0
	for i, words := range [][]string{
		{"身份证", "驾驶证", "居民身份", "签发机关", "护照", "准考证", "passport", "identitycard"},
		{"银行卡", "信用卡", "储蓄卡", "信用社", "bankcard", "debitcard", "creditcard"},
		{"发票", "登机牌", "收据", "增值税", "纳税人", "开票", "电子票", "invoice", "receipt"},
		{"聊天", "聊天记录", "微信群", "微信截图", "wechat", "whatsapp", "聊天截图"},
		{"合同", "工作文档", "内部资料", "会议纪要", "保密", "工资表", "项目报告", "confidential", "internalonly"},
		{"二维码", "收款码", "付款码", "qrcode"},
		{"家庭", "家人", "亲子", "全家福", "宝宝", "私密", "family", "private"},
	} {
		for _, w := range words {
			if strings.Contains(s, w) {
				flags |= 1 << i
				break
			}
		}
	}
	for _, v := range sensitiveDigits.FindAllString(s, 64) {
		if len(v) == 18 && v[6:10] >= "1900" && v[6:10] <= "2099" && v[10:12] >= "01" && v[10:12] <= "12" && v[12:14] >= "01" && v[12:14] <= "31" {
			flags |= riskID
		}
		sum := 0
		for i := len(v) - 1; i >= 0; i-- {
			d := int(v[i] - '0')
			if d > 9 {
				sum = -1
				break
			}
			if (len(v)-i)%2 == 0 {
				d *= 2
				if d > 9 {
					d -= 9
				}
			}
			sum += d
		}
		if sum > 0 && sum%10 == 0 {
			flags |= riskCard
		}
	}
	return flags
}

// Inspect the EXIF GPS directory pointer without extracting coordinates.
func sensitiveGPS(path string) bool {
	f, e := os.Open(path)
	if e != nil {
		return false
	}
	defer f.Close()
	var head [2]byte
	if _, e = io.ReadFull(f, head[:]); e != nil || head != [2]byte{255, 216} {
		return false
	}
	for i := 0; i < 64; i++ {
		var h [4]byte
		if _, e = io.ReadFull(f, h[:]); e != nil || h[0] != 255 || h[1] == 218 {
			return false
		}
		n := int(binary.BigEndian.Uint16(h[2:])) - 2
		if n < 0 {
			return false
		}
		if h[1] != 225 {
			if _, e = f.Seek(int64(n), io.SeekCurrent); e != nil {
				return false
			}
			continue
		}
		b := make([]byte, n)
		if _, e = io.ReadFull(f, b); e != nil {
			return false
		}
		if len(b) < 16 || string(b[:6]) != "Exif\x00\x00" {
			continue
		}
		b = b[6:]
		var order binary.ByteOrder = binary.LittleEndian
		if string(b[:2]) == "MM" {
			order = binary.BigEndian
		} else if string(b[:2]) != "II" {
			return false
		}
		if order.Uint16(b[2:]) != 42 {
			return false
		}
		pos := int(order.Uint32(b[4:]))
		if pos < 0 || pos > len(b)-2 {
			return false
		}
		count := int(order.Uint16(b[pos:]))
		pos += 2
		for j := 0; j < count && pos+12 <= len(b); j++ {
			if order.Uint16(b[pos:]) == 0x8825 && order.Uint32(b[pos+8:]) > 0 {
				return true
			}
			pos += 12
		}
	}
	return false
}
func sensitiveQR(im *image.RGBA) bool {
	if im == nil {
		return false
	}
	w, h := im.Rect.Dx(), im.Rect.Dy()
	if w < 21 || h < 21 {
		return false
	}
	dark := func(x, y int) bool {
		i := im.PixOffset(x, y)
		return int(im.Pix[i])+2*int(im.Pix[i+1])+int(im.Pix[i+2]) < 512
	}
	type finder struct{ x, y, m int }
	var centers []finder
	for y := 1; y < h-1; y++ {
		var runs [5]int
		prev := dark(0, y)
		for x := 0; x < w; x++ {
			d := dark(x, y)
			if d != prev {
				if !d {
					total := 0
					for _, r := range runs {
						total += r
					}
					unit := (total + 3) / 7
					ok := unit > 0 && runs[2] >= 2*unit && runs[2] <= 4*unit
					for _, i := range []int{0, 1, 3, 4} {
						ok = ok && runs[i]*2 >= unit && runs[i]*2 <= 3*unit
					}
					if ok {
						cx := x - runs[4] - runs[3] - runs[2]/2 - 1
						if cx >= 0 && cx < w && y >= 3*unit && y+3*unit < h && dark(cx, y) && !dark(cx, y-2*unit) && !dark(cx, y+2*unit) && dark(cx, y-3*unit) && dark(cx, y+3*unit) {
							distinct := true
							for _, f := range centers {
								if absRisk(f.x-cx) < 4*unit && absRisk(f.y-y) < 4*unit {
									distinct = false
									break
								}
							}
							if distinct {
								centers = append(centers, finder{cx, y, unit})
								for _, p := range centers {
									hor, ver := 0, 0
									for _, q := range centers {
										if q == p || max(p.m, q.m) > 2*min(p.m, q.m) {
											continue
										}
										if absRisk(q.y-p.y) <= 2*p.m {
											hor = max(hor, absRisk(q.x-p.x))
										}
										if absRisk(q.x-p.x) <= 2*p.m {
											ver = max(ver, absRisk(q.y-p.y))
										}
									}
									if min(hor, ver) >= 9*p.m && absRisk(hor-ver) <= max(hor, ver)/4 {
										return true
									}
								}
								if len(centers) > 24 {
									return false
								}
							}
						}
					}
				}
				copy(runs[:], runs[1:])
				runs[4] = 0
				prev = d
			}
			runs[4]++
		}
	}
	return false
}
func absRisk(n int) int {
	if n < 0 {
		return -n
	}
	return n
}
