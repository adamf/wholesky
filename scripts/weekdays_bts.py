#!/usr/bin/env python3
"""Make data/us-weekdays.csv from 1 month of the on-time record.

Usage: python3 -I scripts/weekdays_bts.py RECORD.csv data/us-weekdays.csv [FIRST LAST]

RECORD.csv is 1 month of the Marketing Carrier On-Time Performance table
of the Bureau of Transportation Statistics, with the names of its columns
in the first line, as transtats.bts.gov gives it in its prezipped file.
The file is data: read it with -I, and keep it out of the directory of
this script. FIRST and LAST are the first and the last date that the
table counts, as 2025-11-01 and 2025-11-22. Without them it counts each
date of the file.

The table of the repository is of 1 to 22 November 2025. The 8 dates
after them are the week of Thanksgiving: the Tuesday and the Wednesday
before the holiday had 22,842 and 22,905 flights where an ordinary
Tuesday of that month had 19,500 to 19,900, and the Thursday had 11,963.
From 7 to 14 November the carriers cancelled 590 to 2,779 flights a day
for the limits of a government shutdown. Those flights are counted.

The table that this script writes has 1 row for each carrier that sells
1,000 flights or more on those dates, and 1 row with the code * for all
carriers. A row has the flights of each day of the week, from Monday to
Sunday, as a part of the carrier's mean day. The flights of a day of the
week are the mean over the dates of that day. The mean day is the mean
of the 7 days of the week, so the 7 parts of a row have a mean of 1. A
flight that was cancelled is counted: it was in the schedule.
"""
import csv
import datetime
import sys
from collections import defaultdict


def main():
    record, out = sys.argv[1], sys.argv[2]
    first, last = (sys.argv[3], sys.argv[4]) if len(sys.argv) > 4 else ("", "9999")
    # flights[carrier][date] is the count of flights.
    flights = defaultdict(lambda: defaultdict(int))
    with open(record, newline="") as f:
        for row in csv.DictReader(f):
            date = row["FlightDate"]
            if date < first or date > last:
                continue
            flights[row["IATA_Code_Marketing_Airline"]][date] += 1
            flights["*"][date] += 1
    dates = sorted(flights["*"])
    rows = []
    for carrier in sorted(flights):
        by = flights[carrier]
        total = sum(by.values())
        if total < 1000:
            continue
        days = []
        for day in range(7):
            of = [d for d in dates if datetime.date.fromisoformat(d).weekday() == day]
            days.append(sum(by[d] for d in of) / len(of))
        mean = sum(days) / 7
        shares = [n / mean for n in days]
        rows.append([carrier, dates[0], dates[-1], total] + ["%.3f" % s for s in shares])
    with open(out, "w", newline="") as f:
        w = csv.writer(f, lineterminator="\n")
        w.writerow(["carrier", "first", "last", "flights", "mon", "tue", "wed", "thu", "fri", "sat", "sun"])
        w.writerows(rows)
    print("%s: %d carriers and all carriers, %d dates from %s to %s" % (out, len(rows) - 1, len(dates), dates[0], dates[-1]))


if __name__ == "__main__":
    main()
