package app

import (
	"encoding/csv"
	"net/http"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
)

type popularDish struct {
	DishID   string `json:"dishId"`
	Name     string `json:"name"`
	Quantity int    `json:"quantity"`
}

type shiftSummary struct {
	OrderCount         int           `json:"orderCount"`
	OrderedKopecks     int64         `json:"orderedKopecks"`
	PaidCount          int           `json:"paidCount"`
	RevenueKopecks     int64         `json:"revenueKopecks"`
	AveragePaidKopecks int64         `json:"averagePaidKopecks"`
	DeclinedCount      int           `json:"declinedCount"`
	PopularDishes      []popularDish `json:"popularDishes"`
}

type shiftReport struct {
	Date    string       `json:"date"`
	Orders  []adminOrder `json:"orders"`
	Summary shiftSummary `json:"summary"`
}

type reportPeriod struct {
	start, end time.Time
	location   *time.Location
}

func readReportPeriod(w http.ResponseWriter, r *http.Request, allowAllDates bool) (reportPeriod, bool) {
	location, err := time.LoadLocation("Asia/Tomsk")
	if err != nil {
		handleOrderError(w, err)
		return reportPeriod{}, false
	}
	date := r.URL.Query().Get("date")
	if allowAllDates && date == "" {
		return reportPeriod{location: location}, true
	}
	day, err := time.ParseInLocation(time.DateOnly, date, location)
	if err != nil || day.Year() <= 0 {
		apiError(w, http.StatusBadRequest, "Укажите дату в формате ГГГГ-ММ-ДД.", "date")
		return reportPeriod{}, false
	}
	return reportPeriod{day, day.AddDate(0, 0, 1), location}, true
}

func (day reportPeriod) date() string {
	if day.start.IsZero() {
		return ""
	}
	return day.start.Format(time.DateOnly)
}

func (day reportPeriod) contains(t time.Time) bool {
	return day.start.IsZero() || (!t.Before(day.start) && t.Before(day.end))
}

func (day reportPeriod) paid(order adminOrder) bool {
	return order.PaidAt != nil && day.contains(*order.PaidAt)
}

func (day reportPeriod) summarize(orders []adminOrder) shiftSummary {
	summary := shiftSummary{PopularDishes: []popularDish{}}
	dishes := map[string]popularDish{}
	for _, order := range orders {
		if day.contains(order.CreatedAt) {
			summary.OrderCount++
			summary.OrderedKopecks += order.TotalKopecks
			if order.Status == "declined" {
				summary.DeclinedCount++
			}
		}
		if !day.paid(order) {
			continue
		}
		summary.PaidCount++
		summary.RevenueKopecks += order.TotalKopecks
		for _, line := range order.Items {
			dish, ok := dishes[line.DishID]
			if !ok {
				dish = popularDish{DishID: line.DishID, Name: line.Name}
			}
			dish.Quantity += line.Quantity
			dishes[line.DishID] = dish
		}
	}
	if summary.PaidCount > 0 {
		summary.AveragePaidKopecks = (summary.RevenueKopecks + int64(summary.PaidCount)/2) / int64(summary.PaidCount)
	}
	for _, dish := range dishes {
		summary.PopularDishes = append(summary.PopularDishes, dish)
	}
	sort.Slice(summary.PopularDishes, func(i, j int) bool {
		a, b := summary.PopularDishes[i], summary.PopularDishes[j]
		if a.Quantity != b.Quantity {
			return a.Quantity > b.Quantity
		}
		if a.Name != b.Name {
			return a.Name < b.Name
		}
		return a.DishID < b.DishID
	})
	return summary
}

func (api orderAPI) report(w http.ResponseWriter, r *http.Request, _ adminSession) {
	query := r.URL.Query()
	q := strings.TrimSpace(query.Get("q"))
	day, ok := readReportPeriod(w, r, q != "")
	if !ok {
		return
	}
	status, fulfillment := query.Get("status"), query.Get("fulfillment")
	if !slices.Contains([]string{"", "new", "accepted", "declined", "paid"}, status) {
		apiError(w, http.StatusBadRequest, "Неизвестный статус заказа.", "status")
		return
	}
	if !slices.Contains([]string{"", "pickup", "delivery"}, fulfillment) {
		apiError(w, http.StatusBadRequest, "Неизвестный способ получения.", "fulfillment")
		return
	}
	digits := strings.Map(func(r rune) rune {
		if r >= '0' && r <= '9' {
			return r
		}
		return -1
	}, q)
	if utf8.RuneCountInString(q) > 40 || (q != "" && digits == "") {
		apiError(w, http.StatusBadRequest, "Введите номер заказа или телефон.", "q")
		return
	}
	number := q
	if strings.HasPrefix(q, "№") || strings.HasPrefix(q, "#") {
		number = digits
		digits = ""
	}
	if len(digits) == 11 && digits[0] == '8' {
		digits = "7" + digits[1:]
	}
	clause := ` WHERE ($1 = '' OR o.status = $1) AND ($2 = '' OR o.fulfillment = $2)
		AND ($3 = '' OR o.number::text = $3 OR ($4 <> '' AND position($4 in regexp_replace(o.phone, '[^0-9]', '', 'g')) > 0))`
	args := []any{status, fulfillment, number, digits}
	if !day.start.IsZero() {
		clause += ` AND ((o.created_at >= $5 AND o.created_at < $6) OR (o.paid_at >= $5 AND o.paid_at < $6))`
		args = append(args, day.start.UTC(), day.end.UTC())
	}
	orders, err := api.listAdminOrders(r.Context(), clause+` ORDER BY o.created_at DESC, o.number DESC`, args...)
	if err != nil {
		handleOrderError(w, err)
		return
	}
	if strings.HasSuffix(r.URL.Path, ".csv") {
		day.writeCSV(w, orders)
		return
	}
	writeJSON(w, http.StatusOK, shiftReport{day.date(), orders, day.summarize(orders)})
}

func (day reportPeriod) writeCSV(w http.ResponseWriter, orders []adminOrder) {
	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	filename := "orders-search.csv"
	if !day.start.IsZero() {
		filename = "orders-" + day.date() + ".csv"
	}
	w.Header().Set("Content-Disposition", `attachment; filename="`+filename+`"`)
	writer := csv.NewWriter(w)
	writer.UseCRLF = true
	defer writer.Flush()
	if err := writer.Write([]string{"Номер", "Создан (Томск)", "Оплачен (Томск)", "Статус", "Получение", "Заказано (коп.)", "Оплачено (коп.)"}); err != nil {
		return
	}
	for _, order := range orders {
		paidAt := ""
		if order.PaidAt != nil {
			paidAt = order.PaidAt.In(day.location).Format(time.DateTime)
		}
		var ordered, paid int64
		if day.contains(order.CreatedAt) {
			ordered = order.TotalKopecks
		}
		if day.paid(order) {
			paid = order.TotalKopecks
		}
		if err := writer.Write([]string{
			strconv.FormatInt(order.Number, 10), order.CreatedAt.In(day.location).Format(time.DateTime), paidAt,
			order.Status, order.Fulfillment, strconv.FormatInt(ordered, 10), strconv.FormatInt(paid, 10),
		}); err != nil {
			return
		}
	}
}
