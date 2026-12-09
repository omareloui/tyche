// Package hijri converts dates between the Gregorian and the Hijri (Islamic)
// calendars, by the tabular (arithmetic) Islamic calendar: 30-year cycles of
// 354 and 355-day years, months of 30 and 29 days in turn. Months seen by
// moon sighting or set by the Umm al-Qura calendar can start a day or two
// apart from it.
package hijri

import (
	"fmt"
	"time"
)

// Date is a day of the Hijri calendar, Month 1 (Muharram) to 12.
type Date struct {
	Year, Month, Day int
}

// epoch is the Julian day number of 1 Muharram 1 AH (16 July 622, Julian).
const epoch = 1948440

// unixJDN is the Julian day number of 1970-01-01.
const unixJDN = 2440588

var monthNames = [12]string{
	"Muharram", "Safar", "Rabi' al-Awwal", "Rabi' al-Thani",
	"Jumada al-Ula", "Jumada al-Akhirah", "Rajab", "Sha'ban",
	"Ramadan", "Shawwal", "Dhu al-Qi'dah", "Dhu al-Hijjah",
}

// MonthName is the name of the month m (1 to 12), "" for others.
func MonthName(m int) string {
	if m < 1 || m > 12 {
		return ""
	}
	return monthNames[m-1]
}

// String is the date as e.g. "9 Ramadan 1447 AH".
func (d Date) String() string {
	return fmt.Sprintf("%d %s %d AH", d.Day, MonthName(d.Month), d.Year)
}

// MonthDays is how many days month m of year y has.
func MonthDays(y, m int) int {
	if m == 12 && IsLeap(y) {
		return 30
	}
	if m%2 == 1 {
		return 30
	}
	return 29
}

// IsLeap tells year y has 355 days (Dhu al-Hijjah of 30).
func IsLeap(y int) bool {
	return mod(14+11*y, 30) < 11
}

// toJDN is d's Julian day number.
func (d Date) toJDN() int {
	return d.Day + (59*(d.Month-1)+1)/2 + (d.Year-1)*354 + floorDiv(3+11*d.Year, 30) + epoch - 1
}

func fromJDN(jdn int) Date {
	y := floorDiv(30*(jdn-epoch)+10646, 10631)
	m := 1
	for m < 12 && jdn >= (Date{y, m + 1, 1}).toJDN() {
		m++
	}
	return Date{Year: y, Month: m, Day: jdn - (Date{y, m, 1}).toJDN() + 1}
}

// FromGregorian is the Hijri date of t's day (its year, month and day as
// they are, whatever its zone).
func FromGregorian(t time.Time) Date {
	day := time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, time.UTC)
	return fromJDN(int(floorDiv64(day.Unix(), 86400)) + unixJDN)
}

// Gregorian is d's day, at midnight UTC. A day past its month's end rolls
// over into the next month.
func (d Date) Gregorian() time.Time {
	return time.Unix(int64(d.toJDN()-unixJDN)*86400, 0).UTC()
}

// Anniversary is the Gregorian day of month m and day of year y, the day
// clamped to the month's length (a 30th in a month of 29 is its 29th).
func Anniversary(y, m, day int) time.Time {
	return Date{Year: y, Month: m, Day: min(day, MonthDays(y, m))}.Gregorian()
}

// Next is the first Gregorian day on or after from that falls on the Hijri
// month m and day, its Hijri year with it.
func Next(from time.Time, m, day int) (time.Time, int) {
	y := FromGregorian(from).Year
	from = time.Date(from.Year(), from.Month(), from.Day(), 0, 0, 0, 0, time.UTC)
	for {
		if t := Anniversary(y, m, day); !t.Before(from) {
			return t, y
		}
		y++
	}
}

func mod(a, b int) int {
	return ((a % b) + b) % b
}

func floorDiv(a, b int) int {
	q := a / b
	if (a%b != 0) && ((a < 0) != (b < 0)) {
		q--
	}
	return q
}

func floorDiv64(a, b int64) int64 {
	q := a / b
	if (a%b != 0) && ((a < 0) != (b < 0)) {
		q--
	}
	return q
}
