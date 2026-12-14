package usecase

import (
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"
)

// OrderValidationError is a checkout input problem. Its message is Vietnamese and safe to show to the customer.
type OrderValidationError struct {
	Field   string // "customerName", "address", "phone", "items"
	Message string
}

func (e OrderValidationError) Error() string { return e.Message }

var (
	// Vietnamese mobile numbers: 03x (032-039), 05x (052,055,056,058,059), 07x (070,076-079), 08x (081-089), 09x.
	vnMobile = regexp.MustCompile(`^0(3[2-9]|5[25689]|7[06-9]|8[1-9]|9[0-9])[0-9]{7}$`)
	// Landlines: 0 + 2-digit area code starting with 2 + 8 digits (11 digits).
	vnLandline = regexp.MustCompile(`^02[0-9]{9}$`)
)

// CanonicalPhone turns what a customer types into one stored form: 10 digits starting with 0
// (mobile, e.g. 0912015596) or 11 digits starting with 02 (landline). Accepts a leading 0, +84 or 84,
// with spaces, dots, dashes or brackets as separators. ok is false when the number is not a valid Vietnamese number.
func CanonicalPhone(raw string) (string, bool) {
	var b strings.Builder
	for i, r := range strings.TrimSpace(raw) {
		switch {
		case r >= '0' && r <= '9':
			b.WriteRune(r)
		case r == '+' && i == 0:
			b.WriteRune(r)
		case r == ' ' || r == '.' || r == '-' || r == '(' || r == ')' || r == ' ':
		default:
			return "", false
		}
	}
	s := b.String()
	switch {
	case strings.HasPrefix(s, "+84"):
		s = "0" + s[3:]
	case strings.HasPrefix(s, "+"):
		return "", false
	case strings.HasPrefix(s, "84") && len(s) >= 11:
		s = "0" + s[2:]
	}
	if vnMobile.MatchString(s) || vnLandline.MatchString(s) {
		return s, true
	}
	return "", false
}

func hasControl(s string) bool {
	for _, r := range s {
		if unicode.IsControl(r) {
			return true
		}
	}
	return false
}

func hasLetter(s string) bool {
	for _, r := range s {
		if unicode.IsLetter(r) {
			return true
		}
	}
	return false
}

// validateRecipientName: required, 2-100 characters, letters (with Vietnamese diacritics), spaces, . ' ’ -.
func validateRecipientName(raw *string) (string, error) {
	name := ""
	if raw != nil {
		name = strings.Join(strings.Fields(*raw), " ")
	}
	if name == "" {
		return "", OrderValidationError{"customerName", "Vui lòng nhập họ và tên người nhận."}
	}
	if n := utf8.RuneCountInString(name); n < 2 || n > 100 {
		return "", OrderValidationError{"customerName", "Họ và tên cần từ 2 đến 100 ký tự."}
	}
	for _, r := range name {
		if !(unicode.IsLetter(r) || unicode.IsMark(r) || r == ' ' || r == '.' || r == '\'' || r == '’' || r == '-') {
			return "", OrderValidationError{"customerName", "Họ và tên chỉ gồm chữ cái, khoảng trắng và dấu . ' -"}
		}
	}
	return name, nil
}

// validateAddress: required, 5-300 characters, contains a letter, no control characters.
// Digits, slashes, hyphens, commas and so on are all fine (e.g. "Số 12/3 ngõ 45, P. Đại Bái").
func validateAddress(raw *string) (string, error) {
	addr := ""
	if raw != nil {
		addr = strings.Join(strings.Fields(*raw), " ")
	}
	if addr == "" {
		return "", OrderValidationError{"address", "Vui lòng nhập địa chỉ nhận hàng."}
	}
	if n := utf8.RuneCountInString(addr); n < 5 || n > 300 {
		return "", OrderValidationError{"address", "Địa chỉ cần từ 5 đến 300 ký tự, gồm số nhà, đường, phường/xã, tỉnh/thành."}
	}
	if !hasLetter(addr) || hasControl(addr) {
		return "", OrderValidationError{"address", "Địa chỉ chưa hợp lệ. Vui lòng nhập số nhà, đường, phường/xã, tỉnh/thành."}
	}
	return addr, nil
}

func validatePhone(raw string) (string, error) {
	if strings.TrimSpace(raw) == "" {
		return "", OrderValidationError{"phone", "Vui lòng nhập số điện thoại."}
	}
	p, ok := CanonicalPhone(raw)
	if !ok {
		return "", OrderValidationError{"phone", "Số điện thoại chưa đúng. Nhập số Việt Nam, ví dụ 0912 015 596 hoặc +84 912 015 596."}
	}
	return p, nil
}
