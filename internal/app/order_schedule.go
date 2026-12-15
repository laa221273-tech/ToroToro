package app

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"
	"time"

	"github.com/jackc/pgx/v5"
)

var tomsk = func() *time.Location {
	location, err := time.LoadLocation("Asia/Tomsk")
	if err != nil {
		panic(err) // The application embeds the IANA time zone database.
	}
	return location
}()

type openingHours struct {
	Open  string `json:"open"`
	Close string `json:"close"`
}

type slotIntervalChange struct {
	From    string `json:"from"`
	Minutes int    `json:"minutes"`
}

type restaurantSchedule struct {
	Weekly              map[string]*openingHours `json:"weekly"`
	Exceptions          map[string]*openingHours `json:"exceptions"`
	Paused              bool                     `json:"paused"`
	PreordersEnabled    bool                     `json:"preordersEnabled"`
	PreordersWhenClosed bool                     `json:"preordersWhenClosed"`
	PrepMinutes         int                      `json:"prepMinutes"`
	IntervalMinutes     int                      `json:"intervalMinutes"`
	ContactPhone        string                   `json:"contactPhone"`
	OrderWindow         *openingHours            `json:"orderWindow,omitempty"`
	IntervalChange      *slotIntervalChange      `json:"intervalChange,omitempty"`
}

func minuteOfDay(value string) (int, bool) {
	if value == "24:00" {
		return 24 * 60, true
	}
	t, err := time.Parse("15:04", value)
	return t.Hour()*60 + t.Minute(), err == nil && t.Format("15:04") == value
}

func (s restaurantSchedule) validate() error {
	validHours := func(h *openingHours) bool {
		if h == nil {
			return true
		}
		open, okOpen := minuteOfDay(h.Open)
		close, okClose := minuteOfDay(h.Close)
		return okOpen && okClose && open < close
	}
	if len(s.Weekly) != 7 {
		return catalogError{400, "Задайте график на каждый день недели.", "weekly"}
	}
	for day := 1; day <= 7; day++ {
		hours, present := s.Weekly[strconv.Itoa(day)]
		if !present || !validHours(hours) {
			return catalogError{400, "Проверьте время открытия и закрытия.", "weekly"}
		}
	}
	if s.Exceptions == nil {
		return catalogError{400, "Передайте даты с особым графиком.", "exceptions"}
	}
	for date, hours := range s.Exceptions {
		day, err := time.Parse(time.DateOnly, date)
		if err != nil || day.Year() == 0 || !validHours(hours) {
			return catalogError{400, "Проверьте дату и время в исключениях.", "exceptions"}
		}
	}
	if s.PrepMinutes < 0 || s.PrepMinutes > 24*60 {
		return catalogError{400, "Укажите время приготовления от 0 до 1440 минут.", "prepMinutes"}
	}
	if s.IntervalMinutes < 1 || s.IntervalMinutes > 24*60 {
		return catalogError{400, "Укажите шаг интервалов от 1 до 1440 минут.", "intervalMinutes"}
	}
	if !validHours(s.OrderWindow) {
		return catalogError{400, "Проверьте время начала и окончания приёма заказов.", "orderWindow"}
	}
	if change := s.IntervalChange; change != nil {
		from, ok := minuteOfDay(change.From)
		if !ok || from == 24*60 || change.Minutes < 1 || change.Minutes > 24*60 {
			return catalogError{400, "Укажите время смены шага и интервал от 1 до 1440 минут.", "intervalChange"}
		}
	}
	if _, ok := normalizeOrderPhone(s.ContactPhone); !ok {
		return catalogError{400, "Укажите контактный телефон ресторана.", "contactPhone"}
	}
	return nil
}

func (s restaurantSchedule) hours(day time.Time) *openingHours {
	if hours, ok := s.Exceptions[day.Format(time.DateOnly)]; ok {
		return hours
	}
	weekday := (int(day.Weekday())+6)%7 + 1
	return s.Weekly[strconv.Itoa(weekday)]
}

func (s restaurantSchedule) bounds(day time.Time) (time.Time, time.Time, bool) {
	return s.hours(day).bounds(day)
}

func (h *openingHours) bounds(day time.Time) (time.Time, time.Time, bool) {
	if h == nil {
		return time.Time{}, time.Time{}, false
	}
	from, _ := minuteOfDay(h.Open)
	to, _ := minuteOfDay(h.Close)
	midnight := time.Date(day.Year(), day.Month(), day.Day(), 0, 0, 0, 0, tomsk)
	return midnight.Add(time.Duration(from) * time.Minute), midnight.Add(time.Duration(to) * time.Minute), true
}

type availabilityResult struct {
	Date             string      `json:"date"`
	Today            string      `json:"today"`
	AcceptingNow     bool        `json:"acceptingNow"`
	PreordersEnabled bool        `json:"preordersEnabled"`
	Slots            []time.Time `json:"slots"`
	Message          string      `json:"message"`
	Schedule         string      `json:"schedule"`
	ContactPhone     string      `json:"contactPhone"`
}

func (s restaurantSchedule) available(now, day time.Time) availabilityResult {
	now, day = now.In(tomsk), day.In(tomsk)
	a := availabilityResult{
		Date: day.Format(time.DateOnly), Today: now.Format(time.DateOnly),
		ContactPhone: s.ContactPhone, Slots: []time.Time{},
		Schedule: fmt.Sprintf("%s — выходной", day.Format("02.01.2006")),
	}
	if hours := s.hours(day); hours != nil {
		a.Schedule = fmt.Sprintf("%s с %s до %s по Томску", day.Format("02.01.2006"), hours.Open, hours.Close)
	}
	if s.Paused {
		a.Message = "Ресторан временно приостановил приём заказов."
		return a
	}
	start, end, works := s.bounds(now)
	open := works && !now.Before(start) && now.Before(end)
	morningPreorders := false
	if s.OrderWindow != nil {
		orderFrom, orderUntil, _ := s.OrderWindow.bounds(now)
		if now.Before(orderFrom) || !now.Before(orderUntil) {
			a.Message = fmt.Sprintf("Заказы принимаем с %s до %s по Томску.", s.OrderWindow.Open, s.OrderWindow.Close)
			return a
		}
		morningPreorders = works && now.Before(start)
	}
	prep := time.Duration(s.PrepMinutes) * time.Minute
	a.AcceptingNow = open && !now.Add(prep).After(end)
	a.PreordersEnabled = s.PreordersEnabled && (open || morningPreorders || s.PreordersWhenClosed)
	if !a.AcceptingNow {
		a.Message = "Сейчас ресторан не принимает заказы на ближайшее время."
		if s.OrderWindow != nil && a.PreordersEnabled {
			a.Message = "Можно оформить заказ на доступное время."
		}
	}
	if !a.PreordersEnabled || a.Date < a.Today {
		return a
	}
	from, until, works := s.bounds(day)
	if !works {
		return a
	}
	earliest := now.Add(prep)
	if s.OrderWindow == nil && from.Add(prep).After(earliest) {
		earliest = from.Add(prep)
	}
	step := time.Duration(s.IntervalMinutes) * time.Minute
	var changeAt time.Time
	var changedStep time.Duration
	if change := s.IntervalChange; change != nil {
		fromMinute, _ := minuteOfDay(change.From)
		changeAt = time.Date(day.Year(), day.Month(), day.Day(), 0, fromMinute, 0, 0, tomsk)
		changedStep = time.Duration(change.Minutes) * time.Minute
		if !from.Before(changeAt) {
			step = changedStep
		}
	}
	for slot := from; !slot.After(until); {
		// 24:00 is a valid closing time, but the next midnight belongs
		// to the following day's schedule and its exceptions.
		if slot.Day() == day.Day() && !slot.Before(earliest) && slot.After(now) {
			a.Slots = append(a.Slots, slot)
		}
		next := slot.Add(step)
		// Start the new grid at its boundary even if the previous step would jump over it.
		if slot.Before(changeAt) && !next.Before(changeAt) {
			next, step = changeAt, changedStep
		}
		slot = next
	}
	return a
}

func (s restaurantSchedule) checkTime(now time.Time, selected string) (*time.Time, error) {
	if selected == "" {
		a := s.available(now, now)
		if a.AcceptingNow {
			return nil, nil
		}
		return nil, catalogError{http.StatusConflict, a.Message + " " + a.Schedule, "scheduledFor"}
	}
	slot, err := time.Parse(time.RFC3339, selected)
	if err != nil {
		return nil, catalogError{http.StatusBadRequest, "Выберите время из предложенных интервалов.", "scheduledFor"}
	}
	a := s.available(now, slot)
	for _, offered := range a.Slots {
		if slot.Equal(offered) {
			return &offered, nil
		}
	}
	if a.Message == "" {
		a.Message = "Выбранный интервал больше недоступен."
	}
	return nil, catalogError{http.StatusConflict, a.Message + " " + a.Schedule, "scheduledFor"}
}

func (api orderAPI) availability(w http.ResponseWriter, r *http.Request) {
	var s restaurantSchedule
	var now time.Time
	if err := api.db.QueryRow(r.Context(), "SELECT settings, clock_timestamp() FROM restaurant_schedule WHERE singleton").Scan(&s, &now); err != nil {
		handleOrderError(w, err)
		return
	}
	day := now.In(tomsk)
	if date := r.URL.Query().Get("date"); date != "" {
		var err error
		day, err = time.ParseInLocation(time.DateOnly, date, tomsk)
		if err != nil || day.Year() == 0 || date < now.In(tomsk).Format(time.DateOnly) {
			apiError(w, http.StatusBadRequest, "Выберите сегодняшнюю или будущую дату по Томску.", "date")
			return
		}
	}
	writeJSON(w, http.StatusOK, s.available(now, day))
}

func (api orderAPI) getSchedule(w http.ResponseWriter, r *http.Request, _ adminSession) {
	var s restaurantSchedule
	if err := api.db.QueryRow(r.Context(), "SELECT settings FROM restaurant_schedule WHERE singleton").Scan(&s); err != nil {
		handleOrderError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, s)
}

// A legacy admin may omit the new fields. An explicit null clears the setting.
type scheduleSetting[T any] struct {
	present bool
	value   *T
}

func (field *scheduleSetting[T]) UnmarshalJSON(data []byte) error {
	field.present = true
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	return decoder.Decode(&field.value)
}

func (api orderAPI) putSchedule(w http.ResponseWriter, r *http.Request, _ adminSession) {
	var input struct {
		restaurantSchedule
		OrderWindow    scheduleSetting[openingHours]       `json:"orderWindow"`
		IntervalChange scheduleSetting[slotIntervalChange] `json:"intervalChange"`
	}
	if !decodeJSON(w, r, &input) {
		return
	}
	s := input.restaurantSchedule
	s.OrderWindow, s.IntervalChange = input.OrderWindow.value, input.IntervalChange.value
	ctx := r.Context()
	err := pgx.BeginFunc(ctx, api.db, func(tx pgx.Tx) error {
		if !input.OrderWindow.present || !input.IntervalChange.present {
			var previous restaurantSchedule
			if err := tx.QueryRow(ctx, "SELECT settings FROM restaurant_schedule WHERE singleton FOR UPDATE").Scan(&previous); err != nil {
				return err
			}
			if !input.OrderWindow.present {
				s.OrderWindow = previous.OrderWindow
			}
			if !input.IntervalChange.present {
				s.IntervalChange = previous.IntervalChange
			}
		}
		if err := s.validate(); err != nil {
			return err
		}
		_, err := tx.Exec(ctx, "UPDATE restaurant_schedule SET settings = $1 WHERE singleton", s)
		return err
	})
	if err != nil {
		handleOrderError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, s)
}

func loadOrderRules(ctx context.Context, tx pgx.Tx, lock bool) (restaurantSchedule, int64, time.Time, error) {
	query := `SELECT s.settings, t.city_fee_kopecks, clock_timestamp()
		FROM restaurant_schedule s CROSS JOIN restaurant_delivery_tariff t WHERE s.singleton AND t.singleton`
	if lock {
		query += " FOR SHARE OF s, t"
	}
	var schedule restaurantSchedule
	var tariff int64
	var now time.Time
	err := tx.QueryRow(ctx, query).Scan(&schedule, &tariff, &now)
	return schedule, tariff, now, err
}
