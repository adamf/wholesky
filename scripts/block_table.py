#!/usr/bin/env python3
"""Make the table of the block time of each aircraft type.

The block time of a type over a distance is a line:

    block minutes = ground_minutes + kilometres x 60 / kmh

The kilometres are those of the great circle. The script writes 1 row
for each type of internal/refdata/data/aircraft.csv into
internal/refdata/data/block-times.csv, from 2 sources.

`t100`: the T-100 Segment (All Carriers) table of the Bureau of
Transportation Statistics, July 2025 to June 2026, as scripts/t100_fetch.py
saves it in data/bts/t100/. It has the minutes ramp to ramp that were
flown, by carrier, pair of airports, type and month. The record has the
sum of the ramp minutes of a segment and its departures: the figure of
a segment is a mean, and no middle value. A segment is 1
carrier, pair with a direction and type with 12 departures or more of
scheduled passenger service in the 12 months, ramp minutes, both
airports in airports.dat and 50 km or more. A type with MIN segments or
more has the line of least squares of its segments, each with the weight
of its departures. Only the carriers of the United States report the
minutes.

`adsb`: data/adsb-segments.csv, which scripts/adsb_table.py makes from
flights that were flown in the summer of 2026. It has the middle value
of the minutes in the air of a carrier, pair and type. A type with no
line of the first source and with MIN pairs or more has the line of
least squares of those minutes, and the minutes on the ground of its
body. For a regional jet and a wide-body those are the ramp minutes less
the air minutes of the segments of the first source of that body, each
with the weight of its departures: the lines of the 2 sources are then
on 1 footing. For a turboprop the first source has only aircraft of 9
and of 19 seats at small fields, with 7 and 8 minutes. A turboprop has
GROUND minutes: the taxi out and the taxi in of an airport of fewer than
150,000 movements a year, from EUROCONTROL's standard inputs, as
internal/airport and internal/equipment (GroundMinutes) have them.

`as X`: a type with neither has the figures of the type of its body
(turboprop, regional jet, narrow-body, wide-body) that is nearest by
seats among the types with a line, and the first of the table when 2
are as near.

The figures of the table are flown minutes. A schedule has an allowance
on them: scripts/block_allowance.py makes its table.

The files are data: run this script with `python3 -I` from another
directory.

    python3 -I scripts/block_table.py data/bts/t100 data internal/refdata/data
"""
import collections
import csv
import glob
import importlib.util
import io
import math
import os
import sys
import zipfile

MIN = 50
GROUND = 16


def line(points):
    """The line of least squares of (km, minutes, weight): its value at 0 km and its km an hour."""
    sw = sum(w for _, _, w in points)
    mx = sum(x * w for x, _, w in points) / sw
    my = sum(y * w for _, y, w in points) / sw
    sxx = sum(w * (x - mx) ** 2 for x, _, w in points)
    sxy = sum(w * (x - mx) * (y - my) for x, y, w in points)
    slope = sxy / sxx
    return my - slope * mx, 60 / slope


def main(raw_dir, data_dir, ref_dir):
    here = os.path.dirname(os.path.abspath(__file__))
    spec = importlib.util.spec_from_file_location('t100_table', os.path.join(here, 't100_table.py'))
    t100 = importlib.util.module_from_spec(spec)
    spec.loader.exec_module(t100)
    place = {}
    for r in csv.reader(open(os.path.join(data_dir, 'airports.dat'), encoding='utf-8', errors='replace')):
        if len(r) >= 8 and len(r[4]) == 3 and r[4] not in place:
            try:
                place[r[4]] = (float(r[6]), float(r[7]))
            except ValueError:
                pass

    def km(a, b):
        (la1, lo1), (la2, lo2) = place[a], place[b]
        p1, p2 = math.radians(la1), math.radians(la2)
        h = math.sin((p2 - p1) / 2) ** 2 + math.cos(p1) * math.cos(p2) * math.sin(math.radians(lo2 - lo1) / 2) ** 2
        return 2 * 6371.0 * math.asin(math.sqrt(h))

    seg = collections.defaultdict(lambda: [0.0, 0.0, 0.0])
    for path in sorted(glob.glob(raw_dir + '/t100_segment_all_*.zip')):
        with zipfile.ZipFile(path) as z:
            for r in csv.DictReader(io.TextIOWrapper(z.open('T_T100_SEGMENT_ALL_CARRIER.csv'), encoding='utf-8')):
                dep, seats, ramp = float(r['DEPARTURES_PERFORMED']), float(r['SEATS']), float(r['RAMP_TO_RAMP'])
                typ = t100.TYPES.get(r['AIRCRAFT_TYPE'])
                if r['CLASS'] != 'F' or dep <= 0 or seats <= 0 or ramp <= 0 or not typ:
                    continue
                s = seg[r['CARRIER'], r['ORIGIN'], r['DEST'], typ]
                s[0] += dep
                s[1] += ramp
                s[2] += float(r['AIR_TIME'])
    flown = collections.defaultdict(list)
    stood = collections.defaultdict(lambda: [0.0, 0.0])
    for (carrier, a, b, typ), (dep, ramp, airborne) in sorted(seg.items()):
        if dep >= 12 and a in place and b in place and km(a, b) >= 50:
            flown[typ].append((km(a, b), ramp / dep, dep))
            if 0 < airborne < ramp:
                stood[typ][0] += ramp - airborne
                stood[typ][1] += dep
    air = collections.defaultdict(list)
    with open(os.path.join(data_dir, 'adsb-segments.csv'), newline='') as f:
        for r in csv.DictReader(f):
            if int(r['air_minutes']) > 0 and r['origin'] in place and r['dest'] in place:
                air[r['type']].append((km(r['origin'], r['dest']), int(r['air_minutes']), int(r['departures'])))

    with open(os.path.join(ref_dir, 'aircraft.csv'), newline='') as f:
        types = list(csv.DictReader(f))
    # body is the minutes on the ground of a body: ramp less air of the
    # segments of its types with a line of the first source.
    body = {}
    for b in sorted({t['body'] for t in types}):
        sums = [stood[t['iata']] for t in types if t['body'] == b and len(flown[t['iata']]) >= MIN]
        if b != 'T' and sum(x[1] for x in sums) > 0:
            body[b] = sum(x[0] for x in sums) / sum(x[1] for x in sums)
    print('minutes on the ground by body: ' + ', '.join('%s %.1f' % kv for kv in sorted(body.items())) + ', T %d' % GROUND)
    rows = {}
    for t in types:
        code = t['iata']
        if len(flown[code]) >= MIN:
            ground, kmh = line(flown[code])
            rows[code] = ['t100', len(flown[code]), round(sum(p[2] for p in flown[code])), ground, kmh]
        elif len(air[code]) >= MIN:
            ground, kmh = line(air[code])
            rows[code] = ['adsb', len(air[code]), sum(p[2] for p in air[code]), ground + body.get(t['body'], GROUND), kmh]
    for t in types:
        if t['iata'] not in rows:
            near = min((o for o in types if o['body'] == t['body'] and o['iata'] in rows and not rows[o['iata']][0].startswith('as ')),
                       key=lambda o: abs(int(o['seats']) - int(t['seats'])))
            rows[t['iata']] = ['as ' + near['iata'], 0, 0] + rows[near['iata']][3:]
    with open(os.path.join(ref_dir, 'block-times.csv'), 'w', newline='') as f:
        w = csv.writer(f, lineterminator='\n')
        w.writerow(['type', 'source', 'segments', 'departures', 'ground_minutes', 'kmh'])
        for t in types:
            source, n, dep, ground, kmh = rows[t['iata']]
            w.writerow([t['iata'], source, n, dep, '%.1f' % ground, '%.0f' % kmh])
    print('%d types: %d from the T-100 table, %d from the flown flights, %d as another type' % (
        len(types), sum(r[0] == 't100' for r in rows.values()), sum(r[0] == 'adsb' for r in rows.values()), sum(r[0].startswith('as ') for r in rows.values())))


if __name__ == '__main__':
    main(sys.argv[1], sys.argv[2], sys.argv[3])
