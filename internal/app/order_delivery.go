package app

import (
	"net/http"
	"regexp"
	"strings"
	"unicode"
)

var (
	checkpointAddress = regexp.MustCompile(`(?i)(^|[^\pL])кпп($|[^\pL])`)
	iglakovoAddress   = regexp.MustCompile(`(?i)(^|[^\pL])иглаков(о|а|е|у|ом)($|[^\pL])`)
	explicitTown      = regexp.MustCompile(`(?i)(?:^|[,;]\s*)\s*(?:(?:город|деревня|село|пос[её]лок)\s+|(?:г|с|пос|дер|п)\.\s*|г\s+)([\pL-]+)`)
	streetStart       = regexp.MustCompile(`(?i)^(?:ул(?:ица)?|пер(?:еулок)?|пр(?:осп(?:ект)?)?|пр-кт|пр-т|шоссе|проезд|площадь|набережная|тупик|мкр|квартал|дом|д)(?:[.\s-]|$)`)
)

func isCheckpoint(address string) bool { return checkpointAddress.MatchString(address) }

// A street and house without a locality are local to Seversk. If a separate
// locality is provided, don't silently price it as a local street.
func foreignLocality(address string) bool {
	for _, city := range explicitTown.FindAllStringSubmatch(address, -1) {
		if !strings.EqualFold(city[1], "Северск") && !iglakovoAddress.MatchString(city[1]) {
			return true
		}
	}
	parts := strings.SplitN(address, ",", 2)
	if len(parts) != 2 {
		return false
	}
	rest := strings.TrimSpace(parts[1])
	// "Ленина, дом 10" is a street and house; "Томск, ул. Ленина 10"
	// or "Томск, КПП" contains a separate locality.
	if rest == "" || !strings.ContainsFunc(rest, unicode.IsLetter) {
		return false
	}
	firstRune := []rune(rest)[0]
	if unicode.IsDigit(firstRune) || strings.HasPrefix(strings.ToLower(rest), "дом ") || strings.HasPrefix(strings.ToLower(rest), "д.") {
		return false
	}
	first := strings.TrimSpace(parts[0])
	if strings.EqualFold(first, "Томская область") {
		return foreignLocality(rest)
	}
	return !strings.ContainsFunc(first, unicode.IsDigit) && !streetStart.MatchString(first) && !isCheckpoint(first) &&
		!strings.EqualFold(first, "Северск") && !explicitTown.MatchString(first) && !iglakovoAddress.MatchString(first)
}

func validateDeliveryAddress(address, phone string, placing bool) error {
	fail := func() error {
		return catalogError{http.StatusBadRequest, "Укажите адрес в Северске с улицей и домом или название КПП. Уточнить доставку: " + phone + ".", "address"}
	}
	if !validOrderText(address, 2, 400) || !strings.ContainsFunc(address, unicode.IsLetter) || foreignLocality(address) {
		return fail()
	}
	if isCheckpoint(address) || (!placing && iglakovoAddress.MatchString(address)) {
		return nil
	}
	if !validOrderText(address, 5, 400) || !strings.ContainsFunc(address, unicode.IsDigit) {
		return fail()
	}
	return nil
}

func deliveryCharge(fulfillment, address string, subtotal, cityFee int64) int64 {
	if fulfillment != "delivery" || subtotal >= freeDeliveryKopecks {
		return 0
	}
	if isCheckpoint(address) || iglakovoAddress.MatchString(address) {
		return 20_000
	}
	return cityFee
}
