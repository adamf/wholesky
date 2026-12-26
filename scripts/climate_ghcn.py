#!/usr/bin/env python3
"""Make internal/airport/climate_ghcn.go from the monthly mean temperatures of GHCN-M.

Usage: python3 -I scripts/climate_ghcn.py RECORD.dat RECORD.inv WORLD.json [WORLD.json ...] | gofmt > internal/airport/climate_ghcn.go

RECORD.dat and RECORD.inv are the adjusted monthly mean temperatures of the
Global Historical Climatology Network of NOAA (GHCN-M version 4, the file
with "qcf" in its name) and the list of its stations, as
https://www.ncei.noaa.gov/pub/data/ghcn/v4/ghcnm.tavg.latest.qcf.tar.gz
gives them. The record is not in this repository: it is about 175 MB.
Each WORLD.json is a compiled world (world.json, thanksgiving.json). The
table has each airport of those worlds.

A line of RECORD.dat has a station of 11 characters, a year of 4, the
element TAVG, and then 12 months. Each month is a value of 5 characters in
hundredths of a degree Celsius and 3 flags of 1 character. -9999 is no
value. The second flag is the flag of the quality control, and the script
takes a value only when that flag is a space. A line of RECORD.inv has the
station, its latitude, its longitude, its elevation and its name.

For each station and each month the script takes the mean of the values of
the years FIRST to LAST. A station has a mean for a month when it has LEAST
of those years or more for that month. For each airport and each month the
script takes the mean of the nearest station that has one, by the great
circle. An airport is in the table when the station of each of its 12
months is no more than LIMIT_KM away. Each mean is rounded to a tenth of a
degree, a half away from 0. The distance of a row is that of the furthest
of its stations, rounded up to a whole kilometre.

The script says on the standard error how many airports the worlds have,
how many are in the table, and how far the stations are.
"""
import collections, json, math, sys

FIRST, LAST = 1991, 2020
LEAST = 20
LIMIT_KM = 150


def stations(path):
    out = {}
    with open(path, encoding="ascii", errors="replace") as f:
        for line in f:
            if len(line) < 38:
                continue
            out[line[0:11]] = (float(line[12:20]), float(line[21:30]), line[38:68].strip())
    return out


def means(path):
    """The mean of each month over FIRST to LAST, by station: 12 values, each
    a number or None."""
    total = collections.defaultdict(lambda: [0] * 12)
    count = collections.defaultdict(lambda: [0] * 12)
    flagged = 0
    with open(path, encoding="ascii", errors="replace") as f:
        for line in f:
            if line[15:19] != "TAVG" or not line[11:15].isdigit():
                continue
            if not FIRST <= int(line[11:15]) <= LAST:
                continue
            st = line[0:11]
            for m in range(12):
                o = 19 + 8 * m
                try:
                    v = int(line[o:o + 5])
                except ValueError:
                    continue
                if v == -9999:
                    continue
                if line[o + 6] != " ":
                    flagged += 1
                    continue
                total[st][m] += v
                count[st][m] += 1
    out = {}
    for st in total:
        row = [total[st][m] / count[st][m] / 100 if count[st][m] >= LEAST else None for m in range(12)]
        if any(v is not None for v in row):
            out[st] = row
    return out, flagged


def km(lat1, lon1, lat2, lon2):
    r = 6371.0
    p = math.pi / 180
    a = math.sin((lat2 - lat1) * p / 2) ** 2 + math.cos(lat1 * p) * math.cos(lat2 * p) * math.sin((lon2 - lon1) * p / 2) ** 2
    return 2 * r * math.asin(min(1, math.sqrt(a)))


def tenths(x):
    return int(math.floor(abs(x) * 10 + 0.5)) * (1 if x >= 0 else -1)


def main():
    if len(sys.argv) < 4:
        sys.exit(__doc__)
    where = stations(sys.argv[2])
    mean, flagged = means(sys.argv[1])
    airports = {}
    for path in sys.argv[3:]:
        with open(path, encoding="utf-8") as f:
            for a in json.load(f)["airports"]:
                airports.setdefault(a["iata"], (float(a["lat"]), float(a["lon"])))
    # The stations with a mean, by the whole degree of their latitude.
    band = collections.defaultdict(list)
    for st, row in mean.items():
        if st in where:
            band[math.floor(where[st][0])].append(st)
    reach = int(LIMIT_KM / 111.0) + 1
    rows, over, far = [], [], collections.Counter()
    for iata in sorted(airports):
        lat, lon = airports[iata]
        near = []
        for b in range(math.floor(lat) - reach, math.floor(lat) + reach + 1):
            for st in band.get(b, ()):
                d = km(lat, lon, where[st][0], where[st][1])
                if d <= LIMIT_KM:
                    near.append((d, st))
        near.sort()
        temps, names, furthest = [], [], 0.0
        for m in range(12):
            for d, st in near:
                if mean[st][m] is not None:
                    temps.append(tenths(mean[st][m]))
                    furthest = max(furthest, d)
                    if where[st][2] not in names:
                        names.append(where[st][2])
                    break
        if len(temps) < 12:
            over.append(iata)
            continue
        rows.append((iata, temps, int(math.ceil(furthest)), names))
        for limit in (10, 25, 50, 100, LIMIT_KM):
            if furthest <= limit:
                far[limit] += 1
                break
    sys.stderr.write("%d airports, %d in the table, %d with no station within %d km\n" % (len(airports), len(rows), len(over), LIMIT_KM))
    sys.stderr.write("stations with a mean: %d; values that the quality control flags: %d\n" % (len(mean), flagged))
    sys.stderr.write("the furthest station of an airport is within: %s\n" % ", ".join("%d km: %d" % (k, far[k]) for k in sorted(far)))
    sys.stderr.write("rows with more than 1 station: %d\n" % sum(1 for r in rows if len(r[3]) > 1))
    sys.stderr.write("not in the table: %s\n" % " ".join(over))
    w = sys.stdout.write
    w("// Code generated by scripts/climate_ghcn.py from GHCN-M version 4, the years %d to %d. DO NOT EDIT.\n\n" % (FIRST, LAST))
    w("package airport\n\n")
    w("// climateYears is the years of the record that climateRecord is made\n// from, and climateLimitKM the furthest that a station is from its\n// airport, in kilometres.\n")
    w('const (\n\tclimateYears = "%d-%d"\n\tclimateLimitKM = %d\n)\n\n' % (FIRST, LAST, LIMIT_KM))
    w("// climateRecord is the mean temperature of each month at each airport of\n")
    w("// the compiled worlds, in tenths of a degree Celsius, January first: the\n")
    w("// mean of the years %d to %d at the nearest station of GHCN-M that has\n" % (FIRST, LAST))
    w("// %d of those years or more for the month. km is the distance to the\n" % LEAST)
    w("// furthest of the stations of the row. The comment on a row has the\n// stations. %d airports of the %d have no station within %d km for each\n" % (len(over), len(airports), LIMIT_KM))
    w("// month, and are not in the table.\n")
    w("var climateRecord = map[string]climateRow{\n")
    for iata, temps, d, names in rows:
        w('\t"%s": {t: [12]int16{%s}, km: %d}, // %s\n' % (iata, ", ".join(str(t) for t in temps), d, ", ".join(names)))
    w("}\n")


if __name__ == "__main__":
    main()
