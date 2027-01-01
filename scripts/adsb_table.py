#!/usr/bin/env python3
"""Make the tables of the flown flights that the world compiler reads.

The source is 1 file of the release "aircraft_flight_schedules_2026_quarter3"
of https://github.com/MrAirspace/aircraft-flight-schedules, which has
1 row for each flight that the receivers of ADSB.lol heard from 29 June
to 2 October 2026:

    2026_Q3_detailed_github.parquet
    1,026,954,012 bytes
    sha256 d7cf25ffb128b4ceade6a2b898e6901f829ebf8ac065985fcdaf1787ffa1d1c1

Its licence is the Open Database License 1.0. The file is not in this
repository, and no row of it is. The file is data: run this script with
`python3 -I` from a directory that is not the directory of the file. The
script reads the file with the `duckdb` command (1.5.5 made these
tables) and loads no extension.

    python3 -I scripts/adsb_table.py FILE data data

The second argument is the data directory that has airports.dat,
airlines.dat and t100-segments.csv. The script writes 5 files to the
third. docs/noc.md ("The flights that were flown") has each rule with
its figures.

adsb-operators.csv has each callsign operator of the file that the
script has a carrier of the world for: the 3 letters of the callsign,
the carrier that sells the flight, the name, the country, the flights
of the 13 weeks, and where the row is from.

adsb-carriers.csv has each carrier of those operators with the figures
of the rule that says the file has the carrier's flights, and `covered`
with 1 when the rule holds. `tracked` is the flights with both airports
by the track, and `route_only` the flights with both airports by the
route of the callsign.

adsb-segments.csv has, for each covered carrier, pair of airports and
type of the world, the departures of the 13 weeks and the middle value
of the minutes in the air. The flights of a short day of the source are
not counted, and the flights of the other days of that day of the week
count for it.

adsb-times.csv has, for each covered carrier and pair, the minutes of
the UTC day at which its flights left the runway: 1 minute for each
flight of the mean day.

adsb-fleet.csv has, for each covered carrier and type, the aircraft
that flew 1 flight or more, and the flights.
"""
import collections
import csv
import math
import os
import shutil
import subprocess
import sys
import tempfile

# The window is 13 whole weeks, from Monday 29 June 2026 to Sunday 27
# September 2026 by the UTC date at which the track begins. Each day of
# the week is in it 13 times. The file has 5 days more.
FIRST, AFTER, DAYS = '2026-06-29', '2026-09-28', 91

# A day on which the file has less than SHORT of the rows of the middle
# day of its day of the week is a short day: the source lost a part of
# it. The file has 2 in the window. Saturday 1 August has 0.65 of the
# middle Saturday, with 1 row in 8 from 16:00 UTC, and Sunday 9 August
# has 0.74. The next days are 13 August with 0.83 and 4 July with 0.86.
# The flights of a short day are in no table. The departures of a pair
# on the other days of that day of the week count 13 times their mean,
# so that each day of the week has the same part of the 91 days.
SHORT = 0.8

# An end of a track is near its airport when its level is the ground or
# under NEAR feet.
NEAR = 3000

# 2 rows of 1 aircraft with 1 callsign and 1 pair of airports that begin
# less than SAME hours apart are 2 parts of 1 flight.
SAME = 12

# The rule that says the file has the flights of a carrier. Each figure
# is a whole number, and the carrier's figure is compared as a whole
# number: 94.5 in 100 is 95 in 100, 49.5 is 50, and 4.5 flights a day are
# 5.
MIN_FLIGHTS = 5  # flights a day, on the days that are not short
MIN_TRACKED = 50  # in 100 of the flights have both airports by the track
MIN_JOINED = 95  # in 100 of the pairs of flights of 1 aircraft join


def covered_by(flights, days, tracked, pairs, joined):
    """Say the file has the flights of a carrier, by its 3 figures."""
    return (2 * flights >= (2 * MIN_FLIGHTS - 1) * days
            and 200 * tracked >= (2 * MIN_TRACKED - 1) * flights
            and 200 * joined >= (2 * MIN_JOINED - 1) * pairs)

# A pair with fewer departures than 1 a week is not in the tables.
MIN_DEPARTURES = 13

WIKI = 'https://en.wikipedia.org/wiki/'
CODES = WIKI + 'List_of_airline_codes'

# The callsign operators that airlines.dat does not have, or has under
# another carrier. Each row has the carrier of the world that sells the
# operator's flights, the name of that carrier, its country, the page,
# and what the page says. Each page was read on 31 December 2026.
OPERATORS = {
    'EJU': ('U2', 'easyJet', 'United Kingdom', CODES, 'the row has easyJet Europe with EC and EJU'),
    'EZS': ('U2', 'easyJet', 'United Kingdom', CODES, 'the row has easyJet Switzerland with DS and EZS'),
    'WMT': ('W6', 'Wizz Air', 'Hungary', WIKI + 'Wizz_Air_Malta', 'Wizz Air uses the Maltese AOC on flights throughout Europe, Morocco, South Caucasus and the Middle East'),
    'WUK': ('W6', 'Wizz Air', 'Hungary', WIKI + 'Wizz_Air', 'Wizz Air UK uses WUK; the unit operates flights to and from the United Kingdom on behalf of its Hungarian parent'),
    'NOZ': ('DY', 'Norwegian Air Shuttle', 'Norway', WIKI + 'Norwegian_Air_Shuttle', 'the page has DY and NOZ for Norwegian Air Shuttle'),
    'NSZ': ('DY', 'Norwegian Air Shuttle', 'Norway', WIKI + 'Norwegian_Air_Shuttle', "Norwegian's flights are operated by itself and Norwegian Air Sweden, a fully owned subsidiary, with NSZ"),
    'ITY': ('AZ', 'ITA Airways', 'Italy', WIKI + 'ITA_Airways', 'the page has AZ and ITY'),
    'RUK': ('FR', 'Ryanair', 'Ireland', WIKI + 'Ryanair_UK', 'the page has RK and RUK: it commenced operations on behalf of Ryanair on 12 March 2019'),
    'RYS': ('FR', 'Ryanair', 'Ireland', WIKI + 'Buzz_(Ryanair)', 'the page has RR and RYS: the airline operates charter and scheduled flights on behalf of Ryanair'),
    'QLK': ('QF', 'Qantas', 'Australia', WIKI + 'QantasLink', 'QLK is for the flights of Sunstate Airlines, Alliance Airlines and National Jet Systems; all flights use QF IATA codes'),
    'NWK': ('QF', 'Qantas', 'Australia', WIKI + 'QantasLink', 'Network Aviation aircraft operate under their own, NWK; all flights use QF IATA codes'),
    'SHT': ('BA', 'British Airways', 'United Kingdom', CODES, 'the row has British Airways Shuttle: BA domestic services'),
    'CFE': ('BA', 'British Airways', 'United Kingdom', CODES, 'the row has BA CityFlyer with CJ and CFE'),
    'EFW': ('BA', 'British Airways', 'United Kingdom', CODES, 'the row has BA Euroflyer: British Airways subsidiary based at London Gatwick'),
    'LHX': ('LH', 'Lufthansa', 'Germany', CODES, 'the row has City Airlines with VL and LHX: LH subsidiary'),
    'ROU': ('AC', 'Air Canada', 'Canada', WIKI + 'Air_Canada_Rouge', 'as data/operators.csv: its flights are sold with AC flight numbers; the row of the list has RV and ROU'),
    'JZA': ('AC', 'Air Canada', 'Canada', WIKI + 'Jazz_(airline)', 'as data/operators.csv: Jazz flies under contract to Air Canada; the row of the list has QK and JZA'),
    'ANE': ('IB', 'Iberia', 'Spain', CODES, 'the row has Air Nostrum with YW and ANE; the carrier flies as Iberia Regional, which is the note of this table and was not read on a page'),
    'TKJ': ('VF', 'AJet', 'Turkey', CODES, 'the row has AJet with VF and TKJ, formerly AnadoluJet'),
    'AKJ': ('QP', 'Akasa Air', 'India', CODES, 'the row has Akasa Air with QP and AKJ'),
    'DWI': ('DM', 'Arajet', 'Dominican Republic', CODES, 'the row has Arajet with DM and DWI'),
    'AWG': ('A2', 'Animawings', 'Romania', CODES, 'the row has Animawings with A2 and AWG'),
    'EOK': ('RF', 'Aero K', 'Republic of Korea', CODES, 'the row has Aero K with RF and EOK'),
    'BTK': ('ID', 'Batik Air', 'Indonesia', CODES, 'the row has Batik Air with ID and BTK'),
    'CBJ': ('JD', 'Beijing Capital Airlines', 'China', CODES, 'the row has Beijing Capital Airlines with JD and CBJ'),
    'BEL': ('SN', 'Brussels Airlines', 'Belgium', CODES, 'the row has Brussels Airlines with SN and BEL'),
    'VIV': ('VB', 'VivaAerobus', 'Mexico', CODES, 'the row has Aeroenlaces Nacionales with VB and VIV'),
    'MSC': ('SM', 'Air Cairo', 'Egypt', CODES, 'the row has Air Cairo with SM and MSC'),
    'LNK': ('4Z', 'Airlink', 'South Africa', CODES, 'the row has Airlink with 4Z and LNK'),
    'MAC': ('3O', 'Air Arabia Maroc', 'Morocco', CODES, 'the row has Air Arabia Maroc with 3O and MAC'),
    'JYH': ('AQ', '9 Air', 'China', CODES, 'the row has 9 Air with AQ and JYH'),
    'OCN': ('4Y', 'Discover Airlines', 'Germany', CODES, 'the row has Discover Airlines with 4Y and OCN'),
    'HXA': ('G5', 'China Express Airlines', 'China', CODES, 'the row has China Express Airlines with G5 and HXA'),
    'EPA': ('DZ', 'Donghai Airlines', 'China', CODES, 'the row has Donghai Airlines with DZ and EPA'),
    'CAI': ('XC', 'Corendon Airlines', 'Turkey', CODES, 'the row has Corendon Airlines with XC and CAI'),
    'CUA': ('KN', 'China United Airlines', 'China', CODES, 'the row has China United Airlines with KN and CUA'),
    'CTV': ('QG', 'Citilink', 'Indonesia', CODES, 'the row has Citilink with CTV; the world has Citilink under QG'),
    'FDA': ('JH', 'Fuji Dream Airlines', 'Japan', CODES, 'the row has Fuji Dream Airlines with JH and FDA'),
    'BHA': ('U4', 'Buddha Air', 'Nepal', CODES, 'the row has Buddha Air with U4 and BHA'),
    'AKT': ('5T', 'Canadian North', 'Canada', CODES, 'the row has Canadian North with AKT; the world has Canadian North under 5T'),
    'DTR': ('DX', 'DAT Danish Air Transport', 'Denmark', CODES, 'the row has DAT Danish Air Transport with DX and DTR'),
    'ESR': ('ZE', 'Eastar Jet', 'Republic of Korea', CODES, 'the row has Eastar Jet with ZE and ESR'),
    'ABL': ('BX', 'Air Busan', 'Republic of Korea', CODES, 'the row has Air Busan with BX and ABL'),
    'ASV': ('RS', 'Air Seoul', 'Republic of Korea', CODES, 'the row has Air Seoul with RS and ASV'),
    'ADO': ('HD', 'AIRDO', 'Japan', CODES, 'the row has AIRDO with HD and ADO'),
    'XAX': ('D7', 'AirAsia X', 'Malaysia', CODES, 'the row has AirAsia X with D7 and XAX'),
    'FWI': ('TX', 'Air Caraibes', 'France', CODES, 'the row has Air Caraibes with TX and FWI'),
    'UTY': ('QQ', 'Alliance Airlines', 'Australia', CODES, 'the row has Alliance Airlines with QQ and UTY'),
    'AUR': ('GR', 'Aurigny Air Services', 'United Kingdom', CODES, 'the row has Aurigny Air Services with GR and AUR'),
    'AIZ': ('IZ', 'Arkia Israel Airlines', 'Israel', CODES, 'the row has Arkia Israel Airlines with IZ and AIZ'),
    'ABQ': ('PA', 'Airblue', 'Pakistan', CODES, 'the row has Airblue with PA and ABQ'),
    'BBC': ('BG', 'Biman Bangladesh Airlines', 'Bangladesh', CODES, 'the row has Biman Bangladesh Airlines with BG and BBC'),
    'RPB': ('P5', 'Wingo', 'Colombia', CODES, 'the row has AeroRepublica with P5 and RPB'),
    'LLR': ('9I', 'Alliance Air', 'India', CODES, 'the row has Air India Regional with 9I and LLR'),
}

# The operators of airlines.dat that are not scheduled passenger
# carriers, or whose code in airlines.dat is of another airline.
NOT_CARRIERS = {
    'AUH',  # the Presidential Flight of Abu Dhabi, with the code MO of Calm Air
    'CTV',  # in airlines.dat a school in Spain; the table above has Citilink
}

# The type of the world for each ICAO type of the file that is not a
# type of the reference table (internal/refdata/data/aircraft.csv). The
# stand-ins are those of data/route-equipment.csv, and the E2 jets, the
# CRJ1000, the ARJ21 and the C919 have the member of today nearest in
# seats.
TYPES = {
    'B77L': '772', 'B773': '77W', 'B753': '752', 'B762': '763', 'B764': '763',
    'B733': '73G', 'B735': '73G', 'B736': '73G', 'B734': '73H', 'B37M': '73G', 'B3XM': '7M9',
    'A318': '319', 'A19N': '319', 'A342': '359', 'A343': '359', 'A345': '359', 'A346': '351',
    'A306': '332', 'A310': '788', 'A338': '332',
    'E75S': 'E75', 'E290': 'E90', 'E295': 'E95', 'E135': 'ER4', 'E45X': 'ER4',
    'CRJX': 'CR9', 'AT72': 'AT7', 'AT75': 'AT7', 'AT43': 'AT5', 'AT46': 'AT5', 'DH8B': 'DH1',
    'SU95': 'E90', 'F100': 'E90', 'AJ27': 'E90', 'C919': '320', 'F70': 'E75', 'RJ85': 'E75', 'RJ1H': 'E90',
    'E120': 'SF3', 'D328': 'SF3', 'J328': 'SF3', 'JS41': 'SF3', 'SB20': 'DH3', 'F50': 'AT5',
    'DHC6': 'DHT', 'B190': 'BE1', 'C208': 'CNC', 'PC12': 'CNC', 'BN2P': 'CNC',
}

# A freighter of a type that also flies passengers, by the detailed type
# of the file: "777 F", "777 FDZ", "747 867F", "767 316F/W", "A330 243F",
# "767 381ERBCF", "A321 211(P2F)", "737NG 804SF/W", "A300 F4-605R".
FREIGHTER = r"(^777 ?F)|(F(/W)?$)|(\(F\))|(P2F)|(BCF)|(A300 F4)"

SQL = r"""
create temp table ops as select * from read_csv('{tmp}/ops.csv', header=true, all_varchar=true);
create temp table apts as select * from read_csv('{tmp}/apts.csv', header=true, all_varchar=true);
create temp table types as select * from read_csv('{tmp}/types.csv', header=true, all_varchar=true);

-- days: the rows of each UTC day of the window, and whether the day is
-- short. wt is the part of the weeks of the window that a flight of the
-- day counts for, in parts of 360,360: each count of days from 1 to 13
-- divides that number, so the sum of the parts of a pair is a whole
-- number and is the same in each order of the rows.
create temp table days as
with c as (
  select cast(substr(coalesce(nullif(Track_Origin_DateTime_UTC, '-'), Track_Destination_DateTime_UTC), 1, 10) as date) dd, count(*) n
  from read_parquet('{src}')
  where coalesce(nullif(Track_Origin_DateTime_UTC, '-'), Track_Destination_DateTime_UTC) >= '{first}'
    and coalesce(nullif(Track_Origin_DateTime_UTC, '-'), Track_Destination_DateTime_UTC) < '{after}'
  group by 1),
m as (select isodow(dd) dow, median(n) middle from c group by 1)
select c.dd, c.n, c.n < {short} * m.middle short from c join m on isodow(c.dd) = m.dow;
create temp table weight as
select dd, cast({weeks} * 360360 / count(*) over (partition by isodow(dd)) as bigint) wt from days where not short;

-- f: the rows of the window with a callsign operator, less the short days.
create temp table f as
select row_number() over () rid, ICAO_Hex hex, AC_Type typ, AC_Type_Detailed det, Airline al, Callsign cs,
  try_cast(Track_Origin_DateTime_UTC as timestamp) ot, try_cast(Track_Destination_DateTime_UTC as timestamp) dt,
  regexp_extract_all(Track_Origin_ApplicableAirports, '[A-Z0-9]{{4}}') oa,
  regexp_extract_all(Track_Destination_ApplicableAirports, '[A-Z0-9]{{4}}') da,
  case when Route_Validation_Based_on_Callsign in ('nan','-') then [] else string_split(Route_Validation_Based_on_Callsign, '-') end legs,
  coalesce(Track_Origin_FL_Ft = 'ground' or try_cast(Track_Origin_FL_Ft as int) < {near}, false) near_o,
  coalesce(Track_Destination_FL_Ft = 'ground' or try_cast(Track_Destination_FL_Ft as int) < {near}, false) near_d,
  cast(substr(coalesce(nullif(Track_Origin_DateTime_UTC, '-'), Track_Destination_DateTime_UTC), 1, 10) as date) dd
from read_parquet('{src}')
where length(Airline) = 3 and Airline not in ('nan')
  and coalesce(nullif(Track_Origin_DateTime_UTC, '-'), Track_Destination_DateTime_UTC) >= '{first}'
  and coalesce(nullif(Track_Origin_DateTime_UTC, '-'), Track_Destination_DateTime_UTC) < '{after}'
  and cast(substr(coalesce(nullif(Track_Origin_DateTime_UTC, '-'), Track_Destination_DateTime_UTC), 1, 10) as date) in (select dd from weight);

-- used: the ends that are near 1 airport, by operator and airport.
create temp table used as
select al, apt, count(*) n from (
  select al, oa[1] apt from f where near_o and len(oa) = 1
  union all select al, da[1] from f where near_d and len(da) = 1) group by 1, 2;
-- most: for an end that is near 2 airports or more, the one of them that
-- has the most ends of the operator, and the first by code of 2 that
-- have the same count.
create temp table most_o as
select rid, arg_max(apt, [n, -ord]) apt from (
  select f.rid, u.apt, u.n, row_number() over (partition by f.rid order by u.apt) ord
  from (select rid, al, unnest(oa) apt from f where near_o and len(oa) > 1) f join used u using (al, apt)) group by 1;
create temp table most_d as
select rid, arg_max(apt, [n, -ord]) apt from (
  select f.rid, u.apt, u.n, row_number() over (partition by f.rid order by u.apt) ord
  from (select rid, al, unnest(da) apt from f where near_d and len(da) > 1) f join used u using (al, apt)) group by 1;

-- g: each row with the airport of each end.
create temp table g as
with a as (
  select f.*, coalesce(ot, dt) t, mo.apt mo, md.apt md,
    list_filter(range(1, len(legs)), lambda i: list_contains(oa, legs[i])) lo,
    list_filter(range(1, len(legs)), lambda i: list_contains(da, legs[i+1])) ld
  from f left join most_o mo using (rid) left join most_d md using (rid)),
b as (
  select *,
    case when not near_o then null when len(oa) = 1 then oa[1] when len(lo) > 0 then legs[lo[1]] else mo end o_trk,
    case when not near_d then null when len(da) = 1 then da[1] when len(ld) > 0 then legs[ld[1]+1] else md end d_trk
  from a),
c as (
  select *,
    list_filter(range(1, len(legs)), lambda i: legs[i] = o_trk) po,
    list_filter(range(1, len(legs)), lambda i: legs[i+1] = d_trk) pd
  from b)
select hex, typ, det, al, cs, t, ot, dt, near_o, near_d, dd,
  case when o_trk is not null and d_trk is not null then 'T'
       when o_trk is not null and not near_d and len(po) > 0 then 'O'
       when d_trk is not null and not near_o and len(pd) > 0 then 'D'
       when not near_o and not near_d and len(legs) = 2 then 'V'
       else 'U' end how,
  case when o_trk is not null and d_trk is not null then o_trk
       when o_trk is not null and not near_d and len(po) > 0 then o_trk
       when d_trk is not null and not near_o and len(pd) > 0 then legs[pd[1]]
       when not near_o and not near_d and len(legs) = 2 then legs[1] end o,
  case when o_trk is not null and d_trk is not null then d_trk
       when o_trk is not null and not near_d and len(po) > 0 then legs[po[1]+1]
       when d_trk is not null and not near_o and len(pd) > 0 then d_trk
       when not near_o and not near_d and len(legs) = 2 then legs[2] end d,
  (o_trk is not null and d_trk is not null and len(legs) > 0 and
     len(list_filter(range(1, len(legs)), lambda i: legs[i] = o_trk and legs[i+1] = d_trk)) = 0) differs
from c;

-- h: the flights. A row with the pair of the row before it, of the same
-- aircraft and callsign, that begins less than {same} hours after it is
-- a part of the same flight.
create temp table h as
select * from (
  select *, lag(t) over (partition by hex, cs, o, d order by t) prev from g where o is not null and d is not null and o <> d)
where prev is null or t - prev >= interval {same} hour;

-- p: the flights of the carriers of the world: the operator has a
-- carrier, the type is a passenger type of the world, and the 2
-- airports are in the airport file.
create temp table p as
select ops.carrier c, h.al, h.hex, ao.iata o, ad.iata d, types.type wt, h.how, h.t, h.ot, h.dt, h.near_o, h.near_d, weight.wt part
from h join ops on ops.icao = h.al join types on types.icao = h.typ
  join apts ao on ao.icao = h.o join apts ad on ad.icao = h.d join weight on weight.dd = h.dd
where not regexp_matches(h.det, '{freighter}');

copy (select 'rows of the file' k, count(*) n from read_parquet('{src}')
  union all select 'rows of the window', count(*) from read_parquet('{src}')
     where coalesce(nullif(Track_Origin_DateTime_UTC, '-'), Track_Destination_DateTime_UTC) >= '{first}'
       and coalesce(nullif(Track_Origin_DateTime_UTC, '-'), Track_Destination_DateTime_UTC) < '{after}'
  union all select 'short days', count(*) from days where short
  union all select 'rows of the short days', coalesce(sum(n), 0) from days where short
  union all select 'rows with a callsign operator, less the short days', count(*) from f
  union all select 'rows with a route by the callsign', count(*) from f where len(legs) > 0
  union all select 'both airports by the track', count(*) from g where how = 'T'
  union all select 'both by the track, and the route by the callsign differs', count(*) from g where differs
  union all select 'origin by the track, destination by the route', count(*) from g where how = 'O'
  union all select 'destination by the track, origin by the route', count(*) from g where how = 'D'
  union all select 'both airports by the route only', count(*) from g where how = 'V'
  union all select 'no pair of airports', count(*) from g where how = 'U'
  union all select 'the same airport at both ends', count(*) from g where o = d
  union all select 'rows that are a part of the flight before', (select count(*) from g where o is not null and d is not null and o <> d) - (select count(*) from h)
  union all select 'flights', count(*) from h
  union all select '2 flights of 1 aircraft that begin within 10 minutes', (select count(*) from (select t - lag(t) over (partition by hex order by t) gap from h) where gap < interval 10 minute)
  union all select 'flights of an operator with a carrier', (select count(*) from h join ops on ops.icao = h.al)
  union all select 'of those, a freighter', (select count(*) from h join ops on ops.icao = h.al where regexp_matches(h.det, '{freighter}'))
  union all select 'of those, a type that the world does not have', (select count(*) from h join ops on ops.icao = h.al where h.typ not in (select icao from types))
  union all select 'of those, an airport that the airport file does not have', (select count(*) from h join ops on ops.icao = h.al where h.o not in (select icao from apts) or h.d not in (select icao from apts))
  union all select 'flights of the carriers of the tables', count(*) from p
) to '{tmp}/stats.csv' (header);

copy (select h.al, count(*) flights, count(distinct h.hex) aircraft from h group by 1) to '{tmp}/operators.csv' (header);
copy (select dd, n, short from days order by 1) to '{tmp}/days.csv' (header);
copy (select c, count(*) flights, count(*) filter (where how = 'T') tracked, count(*) filter (where how = 'V') route_only, count(distinct hex) aircraft from p group by 1) to '{tmp}/carriers.csv' (header);
copy (select c, count(*) pairs, count(*) filter (where o = prev_d) joined from (
    select c, o, lag(d) over (partition by hex order by t) prev_d, lag(c) over (partition by hex order by t) prev_c from p)
  where prev_c = c group by 1) to '{tmp}/chain.csv' (header);
copy (select c, o, d, wt, cast((2 * sum(part) + 360360) // 720720 as int) n,
    coalesce(cast(round(median(date_diff('second', ot, dt) / 60.0) filter (where near_o and near_d and dt > ot)) as int), 0) air
  from p group by 1, 2, 3, 4) to '{tmp}/segments.csv' (header);
copy (select c, o, d,
    coalesce(cast(round(median(date_diff('second', ot, dt) / 60.0) filter (where near_o and near_d and dt > ot)) as int), 0) air
  from p group by 1, 2, 3) to '{tmp}/pairs.csv' (header);
copy (select c, o, d, hour(ot) * 60 + minute(ot) m, count(*) n from p where near_o and ot is not null group by 1, 2, 3, 4) to '{tmp}/times.csv' (header);
copy (select c, wt, count(distinct hex) aircraft, count(*) flights from p group by 1, 2) to '{tmp}/fleet.csv' (header);
"""


def read(path):
    with open(path, newline='', encoding='utf-8', errors='replace') as f:
        return list(csv.reader(f))


def minutes_of(counts, k):
    """The k minutes of a pair: counts is the flights by minute of the UTC day.

    The day of the pair begins after its longest time with no departure.
    The flights are in the order of that day, and minute j of k is the
    minute of the flight at the place (j + 0.5) / k of the list.
    """
    marks = sorted(counts)
    gap, start = -1, 0
    for i, m in enumerate(marks):
        before = marks[i - 1]
        wait = (m - before) % 1440 or 1440
        if wait > gap:
            gap, start = wait, i
    order = marks[start:] + marks[:start]
    flights = [m for m in order for _ in range(counts[m])]
    return [flights[int((j + 0.5) * len(flights) / k)] for j in range(k)]


def main():
    if len(sys.argv) != 4:
        sys.exit(__doc__)
    src, data, out = os.path.abspath(sys.argv[1]), sys.argv[2], sys.argv[3]
    if "'" in src:
        sys.exit('the path of the file has a quote')

    # The carriers of the United States keep the T-100 record for each
    # part: a carrier of airlines.dat in the United States, and a carrier
    # with half of its T-100 departures inside the United States.
    home, total = collections.Counter(), collections.Counter()
    for r in csv.DictReader(open(os.path.join(data, 't100-segments.csv'), newline='')):
        total[r['carrier']] += int(r['departures'])
        if r['us'] == 'D':
            home[r['carrier']] += int(r['departures'])
    us = {c for c in total if home[c] * 2 >= total[c]}

    # The operators: airlines.dat has a callsign operator when 1 row that
    # is in use has its 3 letters and a designator of 2 characters.
    ops = {}
    seen = collections.Counter()
    for r in read(os.path.join(data, 'airlines.dat')):
        if len(r) >= 8 and r[7] == 'Y' and len(r[3]) == 2 and len(r[4]) == 3 and r[3] != '\\N':
            seen[r[4]] += 1
            ops[r[4]] = (r[3], r[1], r[6], 'data/airlines.dat', '')
    for icao, n in seen.items():
        if n > 1:
            del ops[icao]
    for icao in NOT_CARRIERS:
        ops.pop(icao, None)
    ops.update(OPERATORS)
    ops = {icao: row for icao, row in ops.items() if row[0] not in us and row[2] != 'United States'}
    refs = read(os.path.join(os.path.dirname(os.path.abspath(__file__)), '..', 'internal', 'refdata', 'data', 'aircraft.csv'))
    types = {r[1]: r[0] for r in refs[1:]}
    types.update(TYPES)

    tmp = tempfile.mkdtemp(prefix='adsb-table-')
    try:
        with open(os.path.join(tmp, 'ops.csv'), 'w', newline='') as f:
            w = csv.writer(f, lineterminator='\n')
            w.writerow(['icao', 'carrier'])
            w.writerows((icao, ops[icao][0]) for icao in sorted(ops))
        with open(os.path.join(tmp, 'apts.csv'), 'w', newline='') as f:
            w = csv.writer(f, lineterminator='\n')
            w.writerow(['icao', 'iata'])
            done = set()
            for r in read(os.path.join(data, 'airports.dat')):
                if len(r) >= 12 and len(r[4]) == 3 and len(r[5]) == 4 and r[5] not in done:
                    done.add(r[5])
                    w.writerow([r[5], r[4]])
        with open(os.path.join(tmp, 'types.csv'), 'w', newline='') as f:
            w = csv.writer(f, lineterminator='\n')
            w.writerow(['icao', 'type'])
            w.writerows(sorted(types.items()))
        sql = SQL.format(src=src, tmp=tmp, near=NEAR, first=FIRST, after=AFTER, same=SAME, freighter=FREIGHTER, short=SHORT, weeks=DAYS // 7)
        subprocess.run(['duckdb', '-csv', '-c', sql], check=True, cwd=tmp, stdout=subprocess.DEVNULL)
        table = lambda name: list(csv.DictReader(open(os.path.join(tmp, name), newline='')))
        stats, per_op, per_carrier, days = table('stats.csv'), table('operators.csv'), table('carriers.csv'), table('days.csv')
        chain, segments, pairs, times, fleet = table('chain.csv'), table('segments.csv'), table('pairs.csv'), table('times.csv'), table('fleet.csv')
    finally:
        shutil.rmtree(tmp)

    for r in stats:
        print('%10s  %s' % (r['n'], r['k']))
    short = [r['dd'] for r in days if r['short'] == 'true']
    print('%10s  the short days' % ' '.join(short))
    whole = len(days) - len(short)

    write = lambda name: csv.writer(open(os.path.join(out, name), 'w', newline=''), lineterminator='\n')

    # adsb-operators.csv. A carrier has 1 name and 1 country: those of
    # the table above when 1 of its operators is in it, and those of its
    # operator with the most flights when none is.
    flights_of = {r['al']: int(r['flights']) for r in per_op}
    names = {}
    for icao in sorted(ops, key=lambda i: (i in OPERATORS, flights_of.get(i, 0), i)):
        names[ops[icao][0]] = ops[icao][1:3]
    w = write('adsb-operators.csv')
    w.writerow(['operator', 'carrier', 'name', 'country', 'flights', 'source_url', 'note'])
    for icao in sorted(ops, key=lambda i: (-flights_of.get(i, 0), i)):
        if flights_of.get(icao, 0) > 0:
            code, _, _, url, note = ops[icao]
            w.writerow([icao, code, names[code][0], names[code][1], flights_of[icao], url, note])

    # adsb-carriers.csv, with the rule.
    joined = {r['c']: (int(r['pairs']), int(r['joined'])) for r in chain}
    covered = set()
    w = write('adsb-carriers.csv')
    w.writerow(['carrier', 'name', 'country', 'flights', 'tracked', 'route_only', 'aircraft', 'pairs', 'joined', 'covered'])
    for r in sorted(per_carrier, key=lambda r: (-int(r['flights']), r['c'])):
        n, tracked = int(r['flights']), int(r['tracked'])
        prs, jn = joined.get(r['c'], (0, 0))
        ok = covered_by(n, whole, tracked, prs, jn)
        if ok:
            covered.add(r['c'])
        w.writerow([r['c'], names[r['c']][0], names[r['c']][1], n, tracked, r['route_only'], r['aircraft'], prs, jn, int(ok)])

    # adsb-segments.csv: the type of a pair with no flight that the track
    # has at both ends has the minutes of the pair.
    air_of = {(r['c'], r['o'], r['d']): int(r['air']) for r in pairs}
    by_pair = collections.Counter()
    for r in segments:
        by_pair[r['c'], r['o'], r['d']] += int(r['n'])
    kept = {key for key, n in by_pair.items() if key[0] in covered and n >= MIN_DEPARTURES}
    w = write('adsb-segments.csv')
    w.writerow(['carrier', 'origin', 'dest', 'type', 'departures', 'air_minutes'])
    rows = [(r['c'], r['o'], r['d'], r['wt'], int(r['n']), int(r['air']) or air_of[r['c'], r['o'], r['d']])
            for r in segments if (r['c'], r['o'], r['d']) in kept]
    w.writerows(sorted(rows))

    # adsb-times.csv: 1 minute for each flight of the mean day of the
    # pair, and 1 minute for a pair with less than 1 flight a day.
    at = collections.defaultdict(collections.Counter)
    for r in times:
        at[r['c'], r['o'], r['d']][int(r['m'])] += int(r['n'])
    w = write('adsb-times.csv')
    w.writerow(['carrier', 'origin', 'dest', 'minutes'])
    for key in sorted(kept):
        if at[key]:
            k = max(1, math.ceil(by_pair[key] / DAYS - 1e-9))
            w.writerow(list(key) + [' '.join('%02d%02d' % divmod(m, 60) for m in minutes_of(at[key], k))])

    # adsb-fleet.csv
    w = write('adsb-fleet.csv')
    w.writerow(['carrier', 'type', 'aircraft', 'flights'])
    w.writerows(sorted((r['c'], r['wt'], int(r['aircraft']), int(r['flights'])) for r in fleet if r['c'] in covered))

    print('%10d  carriers, of which %d are covered' % (len(per_carrier), len(covered)))
    print('%10d  pairs of the covered carriers with %d departures or more' % (len(kept), MIN_DEPARTURES))


if __name__ == '__main__':
    main()
