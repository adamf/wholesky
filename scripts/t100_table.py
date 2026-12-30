#!/usr/bin/env python3
"""Make the tables of the T-100 record that the world compiler reads.

The record is the T-100 Segment (All Carriers) table of the Bureau of
Transportation Statistics, 1 zip file for each month, as
scripts/t100_fetch.py saves them in data/bts/t100/. The files are data:
run this script with `python3 -I` from another directory.

    python3 -I scripts/t100_table.py data/bts/t100 data

It writes 3 files to the second directory.

t100-segments.csv has 1 row for each carrier, pair of airports and type
of the world: the departures performed, the seats and the minutes ramp
to ramp of the 12 months, of the rows of scheduled passenger service
(CLASS F) with departures and seats. `us` is D for a pair inside the
United States, O for a pair that leaves it and I for a pair that comes
in. The carrier is the carrier that flew the flight.

t100-aircraft.csv has each aircraft type code of those rows with the
type of the world that the compiler flies it with, and the share of the
departures. A code with no type is a helicopter, and its rows are not in
the segments.

t100-carriers.csv has each carrier of those rows with its name. The
name is the CARRIER_NAME of the record without the company words. A
CARRIER_NAME with "dba" has 2 names or more: the name is the first after it, which
is the name that the carrier sells under, and for the carriers of BEFORE
the one before it. A name in capital letters is written as a name.
"""
import collections
import csv
import glob
import io
import re
import sys
import zipfile

# The type of the world for each aircraft type code of the record. The
# names are those of the code list L_AIRCRAFT_TYPE. The code 699 has the
# name "A321Neoxlr" in that list, and it is the A321-200 in the rows of
# American, Delta and JetBlue, which have the A321neo under 721. United,
# Hawaiian and Alaska have the A321neo only and report under 721 only,
# and the seats of a departure under each code are those of the 2 types
# in the carriers' fleet tables (docs/noc.md has the figures).
TYPES = {
    '673': 'E75', '677': 'E70', '678': 'E90', '748': 'E95', '675': 'ER4', '676': 'ER4', '674': 'ER4',
    '614': '73H', '838': '7M8', '894': '7M8', '612': '73G', '619': '73G', '615': '73G', '888': '739', '634': '739', '839': '7M9',
    '699': '321', '721': '32Q', '694': '320', '722': '32N', '698': '319', '724': '223', '723': '221', '608': '717',
    '638': 'CR9', '631': 'CR7', '530': 'CR7', '629': 'CR2',
    '622': '752', '623': '752', '626': '763', '624': '763', '625': '763',
    '627': '772', '637': '77W', '887': '788', '889': '789', '837': '781',
    '696': '332', '687': '333', '339': '339', '824': '339', '359': '359', '836': '351', '335': '351',
    '871': '359', '874': '351', '882': '388', '821': '74H', '819': '744', '817': '744',
    '482': 'DH4', '483': 'DH1', '485': 'DHT', '442': 'AT7', '405': 'BE1', '421': 'BE1',
    '432': 'DH3', '435': 'DH3', '449': 'SF3', '632': 'SF3', '412': 'SF3',
    # Light aircraft of 10 seats or fewer, and 2 business jets in scheduled service.
    '416': 'CNC', '415': 'CNC', '125': 'CNC', '035': 'CNC', '479': 'CNC', '079': 'CNC', '131': 'CNC', '194': 'CNC',
    '026': 'CNC', '042': 'CNC', '040': 'CNC', '458': 'CNC', '669': 'CNC', '036': 'CNC', '410': 'CNC', '406': 'CNC',
    '091': 'CNC', '033': 'CNC', '080': 'CNC', '034': 'CNC', '031': 'CNC', '609': 'CNC',
    # Helicopters: the world has none.
    '364': '', '340': '', '317': '', '360': '',
}

# The carriers whose name is the one before "dba" in the record: the name
# after it is the brand of another carrier, or the company's other name.
BEFORE = {'G7', '9X', 'VC', 'SY', 'K2', '5V', 'W7', 'YB'}

WORDS = re.compile(r',?\s+(Inc\.?|LLC|L\.?P\.?|Co\.|Corp\.?|Corporation|Plc|Ltd\.?|S\.A\.( de C\.V\.)?)$', re.I)


def name_of(code, raw):
    parts = re.split(r'\s+(?:d/b/a/?|dba)\s+', re.split(r'\s+f/k/a\s+', raw)[0], flags=re.I)
    name = (parts[0] if code in BEFORE or len(parts) == 1 else parts[1]).strip(' ,')
    while WORDS.search(name):
        name = WORDS.sub('', name).strip(' ,')
    if name.isupper() and len(name) > 5:
        name = name.title()
    return name


def main(raw_dir, out_dir):
    seg = collections.defaultdict(lambda: [0.0, 0.0, 0.0, ''])
    codes = collections.Counter()
    names = {}
    by_carrier = collections.Counter()
    months = []
    for path in sorted(glob.glob(raw_dir + '/t100_segment_all_*.zip')):
        months.append(path[-11:-4])
        with zipfile.ZipFile(path) as z:
            rows = csv.DictReader(io.TextIOWrapper(z.open('T_T100_SEGMENT_ALL_CARRIER.csv'), encoding='utf-8'))
            for r in rows:
                dep, seats = float(r['DEPARTURES_PERFORMED']), float(r['SEATS'])
                if r['CLASS'] != 'F' or dep <= 0 or seats <= 0:
                    continue
                codes[r['AIRCRAFT_TYPE']] += dep
                typ = TYPES.get(r['AIRCRAFT_TYPE'])
                if typ is None:
                    raise SystemExit('no type of the world for the code ' + r['AIRCRAFT_TYPE'])
                if typ == '':
                    continue
                us = 'D' if r['ORIGIN_COUNTRY'] == 'US' and r['DEST_COUNTRY'] == 'US' else 'O' if r['ORIGIN_COUNTRY'] == 'US' else 'I'
                s = seg[(r['CARRIER'], r['ORIGIN'], r['DEST'], typ)]
                s[0] += dep
                s[1] += seats
                s[2] += float(r['RAMP_TO_RAMP'])
                s[3] = us
                names[r['CARRIER']] = r['CARRIER_NAME']
                by_carrier[r['CARRIER']] += dep
    look = {}
    try:
        for r in csv.DictReader(open(raw_dir + '/lookup/L_AIRCRAFT_TYPE.csv', encoding='utf-8')):
            look[r['Code']] = r['Description']
    except OSError:
        pass
    with open(out_dir + '/t100-segments.csv', 'w', newline='') as f:
        w = csv.writer(f, lineterminator='\n')
        w.writerow(['carrier', 'origin', 'dest', 'type', 'departures', 'seats', 'ramp_minutes', 'us'])
        for key in sorted(seg):
            s = seg[key]
            w.writerow(list(key) + [round(s[0]), round(s[1]), round(s[2]), s[3]])
    total = sum(codes.values())
    with open(out_dir + '/t100-aircraft.csv', 'w', newline='') as f:
        w = csv.writer(f, lineterminator='\n')
        w.writerow(['code', 'type', 'departures', 'name'])
        for code, n in sorted(codes.items(), key=lambda kv: (-kv[1], kv[0])):
            w.writerow([code, TYPES[code], round(n), look.get(code, '')])
    with open(out_dir + '/t100-carriers.csv', 'w', newline='') as f:
        w = csv.writer(f, lineterminator='\n')
        w.writerow(['code', 'name', 'departures', 't100_name'])
        for code, n in sorted(by_carrier.items(), key=lambda kv: (-kv[1], kv[0])):
            w.writerow([code, name_of(code, names[code]), round(n), names[code]])
    print('%d months (%s to %s), %d segments, %d carriers, %d departures' % (len(months), months[0], months[-1], len(seg), len(by_carrier), total))


if __name__ == '__main__':
    main(sys.argv[1], sys.argv[2])
