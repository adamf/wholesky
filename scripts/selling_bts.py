#!/usr/bin/env python3
"""Make the table of the carriers that sell the regional flights.

The T-100 record has each flight under the carrier that flew it. The
on-time record of the Bureau of Transportation Statistics (Marketing
Carrier On-Time Performance) has both the carrier that sold a flight
and the carrier that flew it. This script reads 1 month of it, the file
that scripts/taxi_bts.py reads, and writes 1 row for each operator, pair
of airports and selling carrier that is not the operator, with the count
of the flights of the month.

    python3 -I scripts/selling_bts.py data/bts/On_Time_Marketing_..._2025_11.csv data/us-selling-carriers.csv
"""
import collections
import csv
import sys


def main(path, out):
    n = collections.Counter()
    flights = 0
    with open(path, encoding='utf-8', newline='') as f:
        for r in csv.DictReader(f):
            flights += 1
            sells, flies = r['IATA_Code_Marketing_Airline'], r['IATA_Code_Operating_Airline']
            if sells and flies and sells != flies:
                n[(flies, r['Origin'], r['Dest'], sells)] += 1
    with open(out, 'w', newline='') as f:
        w = csv.writer(f, lineterminator='\n')
        w.writerow(['operator', 'origin', 'dest', 'carrier', 'flights'])
        for key in sorted(n):
            w.writerow(list(key) + [n[key]])
    print('%d flights, %d of them flown by 1 carrier for another, %d rows' % (flights, sum(n.values()), len(n)))


if __name__ == '__main__':
    main(sys.argv[1], sys.argv[2])
