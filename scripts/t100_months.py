#!/usr/bin/env python3
"""Print the seats and the passengers of the mean day of each month.

usage: python3 -I scripts/t100_months.py data/bts/t100

The directory has the monthly files of the T-100 Segment (All Carriers)
table that scripts/t100_fetch.py saves. The script reads the rows of
scheduled passenger service (class F) that have seats. For each month it
prints the seats and the passengers of the mean day, each over the mean
day of all the months, and the passengers over the seats.

The column of the seats is monthSeats in internal/market/day.go: the
world's schedule is the same in each month, and an airline flies fewer
seats in a month with fewer travellers.
"""
import calendar
import csv
import glob
import io
import os
import sys
import zipfile


def main():
    if len(sys.argv) != 2:
        raise SystemExit(__doc__)
    months = {}
    for path in sorted(glob.glob(os.path.join(sys.argv[1], 't100_segment_all_*.zip'))):
        with zipfile.ZipFile(path) as z:
            for name in z.namelist():
                if not name.lower().endswith('.csv'):
                    continue
                with z.open(name) as raw:
                    for row in csv.DictReader(io.TextIOWrapper(raw, encoding='utf-8', errors='replace')):
                        if row.get('CLASS') != 'F':
                            continue
                        try:
                            seats, passengers = float(row['SEATS'] or 0), float(row['PASSENGERS'] or 0)
                        except ValueError:
                            continue
                        if seats <= 0:
                            continue
                        m = months.setdefault((int(row['YEAR']), int(row['MONTH'])), [0.0, 0.0])
                        m[0] += seats
                        m[1] += passengers
    if not months:
        raise SystemExit('no monthly file in %s' % sys.argv[1])
    days = {ym: calendar.monthrange(*ym)[1] for ym in months}
    total = sum(days.values())
    seats = sum(m[0] for m in months.values()) / total
    passengers = sum(m[1] for m in months.values()) / total
    print('%d months, %d days: %.0f seats and %.0f passengers on the mean day, %.4f of the seats full' % (
        len(months), total, seats, passengers, passengers / seats))
    print('month    seats a day  of the mean  passengers a day  of the mean  full')
    for ym in sorted(months, key=lambda k: (k[1], k[0])):
        s, p = months[ym][0] / days[ym], months[ym][1] / days[ym]
        print('%d-%02d %12.0f %12.3f %16.0f %12.3f %5.3f' % (ym[0], ym[1], s, s / seats, p, p / passengers, p / s))


if __name__ == '__main__':
    main()
