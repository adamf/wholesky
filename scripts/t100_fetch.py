#!/usr/bin/env python3
"""Fetch months of the T-100 Segment (All Carriers) table from TranStats.

usage: python3 -I scripts/t100_fetch.py data/bts/t100 YYYY-MM [YYYY-MM ...]

The table is the Bureau of Transportation Statistics' T-100 Segment (All
Carriers): each non-stop segment that a carrier of the United States or a
foreign carrier flew to, from or in the United States in a month, by
aircraft type and class of service. The page of the table is
https://www.transtats.bts.gov/DL_SelectFields.aspx?gnoyr_VQ=FMG and its
form gives 1 month as a zip file with 1 CSV file in it.

Each month is saved as OUTDIR/t100_segment_all_YYYY_MM.zip. A month that
is there already is not fetched again. The script waits between 2 months.
"""
import http.cookiejar
import os
import re
import sys
import time
import urllib.parse
import urllib.request

PAGE = 'https://www.transtats.bts.gov/DL_SelectFields.aspx?gnoyr_VQ=FMG&QO_fu146_anzr=Nv4%20Pn44vr45'
AGENT = 'Mozilla/5.0 (t100 fetch script)'

# The fields that the schedule and the bridge of the money read.
FIELDS = [
    'DEPARTURES_SCHEDULED', 'DEPARTURES_PERFORMED', 'PAYLOAD', 'SEATS', 'PASSENGERS', 'FREIGHT', 'MAIL',
    'DISTANCE', 'RAMP_TO_RAMP', 'AIR_TIME',
    'UNIQUE_CARRIER', 'AIRLINE_ID', 'UNIQUE_CARRIER_NAME', 'REGION', 'CARRIER', 'CARRIER_NAME', 'CARRIER_GROUP_NEW',
    'ORIGIN', 'ORIGIN_CITY_NAME', 'ORIGIN_COUNTRY', 'DEST', 'DEST_CITY_NAME', 'DEST_COUNTRY',
    'AIRCRAFT_GROUP', 'AIRCRAFT_TYPE', 'AIRCRAFT_CONFIG', 'YEAR', 'MONTH', 'CLASS', 'DATA_SOURCE',
]


def hidden(page, name):
    m = re.search(r'<input type="hidden" name="%s" id="%s" value="([^"]*)"' % (name, name), page)
    if not m:
        raise SystemExit('the page has no field %s: the form changed' % name)
    return m.group(1)


def main():
    out = sys.argv[1]
    months = sys.argv[2:]
    os.makedirs(out, exist_ok=True)
    jar = http.cookiejar.CookieJar()
    opener = urllib.request.build_opener(urllib.request.HTTPCookieProcessor(jar))
    opener.addheaders = [('User-Agent', AGENT)]
    for n, ym in enumerate(months):
        year, month = ym.split('-')
        dst = os.path.join(out, 't100_segment_all_%s_%s.zip' % (year, month))
        if os.path.exists(dst) and os.path.getsize(dst) > 0:
            print('have', dst)
            continue
        if n:
            time.sleep(8)
        page = opener.open(PAGE, timeout=120).read().decode('utf-8', 'replace')
        for f in FIELDS:
            if 'name="%s"' % f not in page:
                raise SystemExit('the form has no field %s' % f)
        form = [
            ('__EVENTTARGET', ''), ('__EVENTARGUMENT', ''), ('__LASTFOCUS', ''),
            ('__VIEWSTATE', hidden(page, '__VIEWSTATE')),
            ('__VIEWSTATEGENERATOR', hidden(page, '__VIEWSTATEGENERATOR')),
            ('__EVENTVALIDATION', hidden(page, '__EVENTVALIDATION')),
            ('cboGeography', 'All'), ('cboYear', year), ('cboPeriod', str(int(month))),
            ('btnDownload', 'Download'),
        ]
        form += [(f, 'on') for f in FIELDS]
        req = urllib.request.Request(PAGE, data=urllib.parse.urlencode(form).encode(), headers={'Referer': PAGE})
        resp = opener.open(req, timeout=600)
        kind = resp.headers.get('Content-Type', '')
        name = resp.headers.get('Content-Disposition', '')
        body = resp.read()
        if not body.startswith(b'PK'):
            print('%s: the answer is not a zip file (%s, %d bytes): %r' % (ym, kind, len(body), body[:200]))
            raise SystemExit(1)
        with open(dst, 'wb') as fh:
            fh.write(body)
        print('%s: %d bytes, %s, %s -> %s' % (ym, len(body), kind, name, dst))


main()
