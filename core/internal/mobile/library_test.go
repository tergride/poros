package mobile

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"image"
	"image/color"
	"image/png"
	"strings"
	"testing"

	"PorosCore/internal/qr"
)

func TestQRPreviewAndDiscard(t *testing.T) {
	var host Host
	defer host.Close()
	if _, err := host.Info(t.TempDir(), new(testKeys)); err != nil {
		t.Fatal(err)
	}
	const id = "550e8400-e29b-41d4-a716-446655440000"
	rows, err := qr.Encode("vless://" + id + "@edge.example:443?security=tls#Lab")
	if err != nil {
		t.Fatal(err)
	}
	const scale = 5
	side := (len(rows) + 8) * scale
	picture := image.NewGray(image.Rect(0, 0, side, side))
	for y := range side {
		for x := range side {
			i, j := x/scale-4, y/scale-4
			if i < 0 || j < 0 || i >= len(rows) || j >= len(rows) || rows[j][i] == '0' {
				picture.SetGray(x, y, color.Gray{Y: 255})
			}
		}
	}
	var data bytes.Buffer
	if err := png.Encode(&data, picture); err != nil {
		t.Fatal(err)
	}
	send := func(r request) string {
		b, err := json.Marshal(r)
		if err != nil {
			t.Fatal(err)
		}
		return string(host.Call(b))
	}
	p := send(request{Action: "preview", Kind: "qr", Text: base64.StdEncoding.EncodeToString(data.Bytes())})
	if !strings.Contains(p, `"names":["Lab"]`) || strings.Contains(p, id) {
		t.Fatal("expected redacted preview")
	}
	token := host.preview.Token
	send(request{Action: "discard"})
	if send(request{Action: "confirm", Token: token}) != `{"error":"preview_expired"}` ||
		!strings.Contains(send(request{Action: "library"}), `"servers":[]`) {
		t.Fatal("discarded preview was applied")
	}
	if send(request{Action: "preview", Kind: "qr", Text: "!"}) != `{"error":"bad_picture"}` {
		t.Fatal("invalid image accepted")
	}
}
