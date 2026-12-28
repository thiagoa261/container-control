package views

import (
	"fmt"
	"strings"
	"time"

	"rsc.io/qr"

	"github.com/thiagoa261/container-control/internal/store"
)

type AccountData struct {
	Shell         Shell
	TwoFactor     bool
	RecoveryCodes int
	Tokens        []store.Token
	Now           time.Time
}

type TwoFactorForm struct {
	Secret string
	QR     QRCode
	Error  string
}

// QRCode é o desenho pronto para um SVG, com um ponto por unidade.
type QRCode struct {
	Size int
	Path string
}

func NewQRCode(text string) (QRCode, error) {
	code, err := qr.Encode(text, qr.M)
	if err != nil {
		return QRCode{}, err
	}

	var path strings.Builder
	for y := range code.Size {
		for x := range code.Size {
			if code.Black(x, y) {
				fmt.Fprintf(&path, "M%d %dh1v1h-1z", x, y)
			}
		}
	}

	return QRCode{Size: code.Size, Path: path.String()}, nil
}

// ViewBox inclui a borda branca de quatro pontos que os leitores exigem.
func (c QRCode) ViewBox() string {
	return fmt.Sprintf("-4 -4 %d %d", c.Size+8, c.Size+8)
}

// spacedSecret separa a chave em grupos de quatro, para digitar sem se perder.
func spacedSecret(secret string) string {
	var groups []string
	for len(secret) > 4 {
		groups = append(groups, secret[:4])
		secret = secret[4:]
	}

	return strings.Join(append(groups, secret), " ")
}

func recoveryCodesLeft(count int) string {
	switch count {
	case 0:
		return "Os códigos de recuperação acabaram. Desligue e ligue de novo para receber outros."
	case 1:
		return "Resta 1 código de recuperação."
	default:
		return fmt.Sprintf("Restam %d códigos de recuperação.", count)
	}
}
