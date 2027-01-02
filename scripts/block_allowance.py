#!/usr/bin/env python3
"""Make the table of the allowance of a scheduled block.

A carrier schedules a leg for more minutes than the leg takes on the
mean day. The table has, for each of 6 bands of distance:

    allowance_minutes  the mean of (scheduled minutes - flown minutes)
                       of the flown flights of the band
    met                the flights in 100 whose flown minutes were not
                       over their scheduled minutes
    p5 ... p95         the points 5, 10, ... 95 in 100 of (flown minutes
                       - mean flown minutes of the pair)

The source is the Reporting Carrier On-Time Performance table of the
Bureau of Transportation Statistics (the "Marketing Carrier" file), for
November 2025: data/bts/On_Time_Marketing_Carrier_On_Time_Performance_
(Beginning_January_2018)_2025_11.csv. It has, for each flight of a
carrier of the United States that reports, the scheduled minutes from
gate to gate (CRSElapsedTime), the minutes that were flown
(ActualElapsedTime) and the distance in statute miles. A flight that
was cancelled or diverted, or that the file marks as a duplicate, is not
read. The file names no aircraft type: the table is by distance only.

A pair is 1 operating carrier and 2 airports with a direction. The
spread is over the pairs with PAIR flown flights or more. The mean of a
pair is the figure that internal/refdata/data/block-times.csv has for a
type of the T-100 record: that record has the sum of the ramp minutes of
a segment, which gives a mean and no middle value.

The script also prints the allowance by the kind of the carrier
(internal/refdata/data/carrier-models.csv). Those figures are measured
and not used: a kind is 2 or 3 carriers here, and 1 carrier is most of
the figure of its kind.

The file is data: run this script with `python3 -I` from another
directory. 2 runs write the same bytes.

    python3 -I scripts/block_allowance.py data/bts/On_Time_..._2025_11.csv internal/refdata/data
"""
import collections
import csv
import os
import sys

PAIR = 20
MILE = 1.609344
BANDS = [0, 500, 1000, 1500, 2500, 4000]
POINTS = list(range(5, 100, 5))
SOURCE = 'on-time 2025-11'


def band(km):
    """The first kilometre of the band of a distance."""
    return max(b for b in BANDS if km >= b)


def point(ordered, q):
    """The point q in 100 of a list in order, with a straight line between 2 values."""
    k = (len(ordered) - 1) * q / 100
    lo = int(k)
    hi = min(lo + 1, len(ordered) - 1)
    return ordered[lo] + (ordered[hi] - ordered[lo]) * (k - lo)


def number(text):
    try:
        return float(text)
    except ValueError:
        return None


def main(ontime, ref_dir):
    kind = {}
    with open(os.path.join(ref_dir, 'carrier-models.csv'), newline='') as f:
        for r in csv.DictReader(f):
            kind[r['carrier']] = {'lcc': 'low-cost', 'ulcc': 'ultra-low-cost'}.get(r['model'], 'network')
    flights = []
    with open(ontime, encoding='utf-8', errors='replace', newline='') as f:
        rd = csv.reader(f)
        col = {name.strip(): i for i, name in enumerate(next(rd))}
        for r in rd:
            if len(r) <= col['Duplicate'] or r[col['Duplicate']] == 'Y':
                continue
            if r[col['Cancelled']].startswith('1') or r[col['Diverted']].startswith('1'):
                continue
            scheduled, flown, miles = number(r[col['CRSElapsedTime']]), number(r[col['ActualElapsedTime']]), number(r[col['Distance']])
            if not scheduled or not flown or not miles or scheduled <= 0 or flown <= 0:
                continue
            pair = (r[col['Operating_Airline']].strip(), r[col['Origin']], r[col['Dest']])
            flights.append((band(miles * MILE), kind.get(r[col['IATA_Code_Marketing_Airline']].strip(), 'network'), pair, scheduled, flown))

    total = collections.defaultdict(lambda: [0, 0.0])
    for _, _, pair, _, flown in flights:
        total[pair][0] += 1
        total[pair][1] += flown
    rows = []
    for b in BANDS:
        mine = [f for f in flights if f[0] == b]
        over = sorted(f[4] - total[f[2]][1] / total[f[2]][0] for f in mine if total[f[2]][0] >= PAIR)
        allowance = sum(f[3] - f[4] for f in mine) / len(mine)
        met = 100 * sum(1 for f in mine if f[4] <= f[3]) / len(mine)
        rows.append([b, SOURCE, len(mine), '%.1f' % allowance, '%.1f' % met] + ['%.1f' % point(over, q) for q in POINTS])
    with open(os.path.join(ref_dir, 'block-allowance.csv'), 'w', newline='') as f:
        w = csv.writer(f, lineterminator='\n')
        w.writerow(['km_from', 'source', 'flights', 'allowance_minutes', 'met'] + ['p%d' % q for q in POINTS])
        w.writerows(rows)

    print('%d flown flights, %d pairs of %d flights or more' % (len(flights), sum(1 for n, _ in total.values() if n >= PAIR), PAIR))
    print('measured and not used: the allowance in minutes, and the flights, by the kind of the carrier')
    for k in ('network', 'low-cost', 'ultra-low-cost'):
        cells = []
        for b in BANDS:
            mine = [f for f in flights if f[0] == b and f[1] == k]
            cells.append('%d km: %.1f (%d)' % (b, sum(f[3] - f[4] for f in mine) / len(mine), len(mine)) if mine else '%d km: none' % b)
        every = [f for f in flights if f[1] == k]
        print('  %s %.1f (%d) | %s' % (k, sum(f[3] - f[4] for f in every) / len(every), len(every), ', '.join(cells)))


if __name__ == '__main__':
    if len(sys.argv) != 3:
        sys.exit(__doc__)
    main(sys.argv[1], sys.argv[2])
