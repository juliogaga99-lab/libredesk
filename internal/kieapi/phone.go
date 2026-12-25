package kieapi

import (
	"strings"
	"unicode"
)

// NormalizePeer stores phone peers as digits so LibreDesk recipient lookup can reuse the WhatsApp identity query.
func NormalizePeer(peer string) string {
	peer = strings.TrimSpace(peer)
	if peer == "" {
		return ""
	}
	digits := strings.TrimPrefix(peer, "+")
	if isDigits(digits) {
		return digits
	}
	return peer
}

// SendAddress restores an international phone number when the stored identity is digits-only.
func SendAddress(identifier string) string {
	identifier = strings.TrimSpace(identifier)
	if isDigits(identifier) {
		return "+" + identifier
	}
	return identifier
}

func isDigits(s string) bool {
	if s == "" {
		return false
	}
	for _, r := range s {
		if !unicode.IsDigit(r) {
			return false
		}
	}
	return true
}

// MaskPhone hides the middle digits of a phone number for operator displays.
func MaskPhone(phone string) string {
	phone = strings.TrimSpace(phone)
	if phone == "" {
		return ""
	}
	prefix := ""
	digits := phone
	if strings.HasPrefix(phone, "+") {
		prefix = "+"
		digits = phone[1:]
	}
	if !isDigits(digits) {
		if len(phone) <= 4 {
			return "****"
		}
		return phone[:2] + strings.Repeat("*", len(phone)-4) + phone[len(phone)-2:]
	}
	if len(digits) <= 4 {
		return prefix + strings.Repeat("*", len(digits))
	}
	keepHead, keepTail := 3, 2
	if len(digits) < 8 {
		keepHead, keepTail = 2, 2
	}
	return prefix + digits[:keepHead] + strings.Repeat("*", len(digits)-keepHead-keepTail) + digits[len(digits)-keepTail:]
}

func IsGroupID(id string) bool {
	return strings.HasPrefix(id, "grp_")
}
