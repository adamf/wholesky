# Sources of the reference data

This file names where each data file in `data/` comes from and when it
was read. Each number in a compiled table has a basis letter:

| Letter | Meaning |
| --- | --- |
| S | Read from the named source. |
| C | Computed from sourced data. |
| P | Read from a public reproduction of an industry table. |
| X | Taken from a worked example in an IATA document. |
| R | Recalled from published material and not checked again. |
| E | An estimate. |

Check an R or E value before you quote it.

## Public data sets, as their publishers serve them

| File | Source | Read |
| --- | --- | --- |
| `jet-fuel-gulf-coast-daily.csv` | US Energy Information Administration, series `EER_EPJK_PF4_RGC_DPG`: U.S. Gulf Coast kerosene-type jet fuel spot price FOB, dollars per gallon, daily from 2 April 1990. `https://www.eia.gov/dnav/pet/hist/EER_EPJK_PF4_RGC_DPGD.htm` | 18 November 2026 |
| `brent-monthly.csv` | US Energy Information Administration, series `RBRTE`: Europe Brent spot price FOB, dollars per barrel, monthly from May 1987. | 18 November 2026 |
| `airfare-city-pairs.csv` | US Department of Transportation, Consumer Airfare Report, Table 1: the 1,000 largest city-pair markets of the contiguous states. Passengers a day each way, average one-way fare, the largest carrier and the lowest-fare carrier with their shares and fares. Quarters 2025 Q2 to 2026 Q1. `https://data.transportation.gov/resource/4f3n-jbg2` | 18 November 2026 |
| `airfare-airport-pairs.csv` | The same report, Table 1a: the airport pairs within those markets. `https://data.transportation.gov/resource/tfrh-tu9e` | 18 November 2026 |

Both agencies publish these as public-domain government data. The files
are the published values with the columns renamed. No row is changed.

## Compiled tables

### `aircraft.csv`

| Columns | Source | Basis |
| --- | --- | --- |
| Fuel: `lto_fuel_kg`, `burn_fixed_kg`, `burn_kg_per_km` | EUROCONTROL's master emissions calculator, distributed with the EMEP/EEA air pollutant emission inventory guidebook 2023, chapter 1.A.3.a. It gives the fuel for a landing and take-off cycle and for climb, cruise and descent at stage lengths from 125 nm to the type's range. The fixed and per-kilometre terms are a straight line fitted to those values. | C |
| `mtow_tonnes`, `seats` | Manufacturers' type data. Seats are a typical layout. | R |
| `value_new_musd`, `lease_new_kusd_month`, `lease_10y_kusd_month` | Appraisers' values and lease rates as trade press reproduced them: AVAC through Aviation Strategy (2015, 2019, 2020), IBA (September 2024), Acumen (2026). The `basis` column of each row says which of the three is S and which is E. Appraisers differ by 5 to 15 per cent. | S or E by row |
| `maintenance_usd_block_hour` | Scaled from IATA's Maintenance Cost Executive Commentary for FY2024 (1,522 dollars a flight hour across the fleet) and older Aircraft Commerce figures by type. | E |
| `turn_full_min`, `turn_minimum_min` | The terminal servicing charts in Airbus's and Boeing's Airplane Characteristics for Airport Planning documents and Embraer's airport planning manuals. | S or E by row |

The 15 types from `CNC` to `7M9` came on 30 December 2026 with the
schedule by the local clock. Their seats and take-off weights were read
on that day in the type's article in Wikipedia: Cessna 208 Caravan (9
passengers, and 3,995 kg from <https://cessna.txtav.com/en/turboprop/grand-caravan-ex>),
Beechcraft 1900 (19, 7,764 kg), De Havilland Canada DHC-6 Twin Otter
(19, and 12,500 lb, which is 5,670 kg), Saab 340 (34, 13,154 kg), De Havilland Canada Dash 8
(37 and 15,600 kg for the -100, 50 and 19,505 kg for the -300), ATR 42
(48, 18,600 kg), Bombardier CRJ100/200 (50, 24,041 kg), Embraer ERJ
family (50, and 24,100 kg, which is the figure of the 145XR), Bombardier
CRJ700 series (70, 33,000 kg), Embraer E-Jet family (72 and 38,600 kg
for the 170, 52,290 kg for the 195), Boeing 717 (117 in 1 class, 49,895
kg), Boeing 737 Next Generation (85,139 kg for the -900ER) and Boeing
737 MAX (193 in 2 classes and 88,300 kg for the MAX 9). The 122 seats
of the Embraer 195 and the 180 of the 737-900ER are those of the table
of <https://en.wikipedia.org/wiki/Fuel_economy_in_aircraft>. Each other
number of the 15 rows is an estimate, basis E, scaled from the type
that the `basis` column names after `scaled:`: the 3 fuel numbers by
the ratio of the take-off weights to the power 2/3, the values, the
rents and the maintenance by the ratio, and the turns as they are. A
type that is out of production has no new value. The scaled fuel of 4
types was set beside the sector figures of the Wikipedia table: the
Beechcraft 1900D burns 1.00 kg a kilometre over 226 nautical miles
there and 1.00 by the row, the CRJ700 2.45 over 574 and 2.29, the Saab
340 1.1 over 300 and 1.31, and the CRJ200 1.80 over 580 and 1.84.

### `cabin-layouts.csv`

The seats of each cabin of an aircraft type, at a carrier or at each
carrier of a kind. `internal/cabins` reads it, and its comment has the
order in which a carrier's layout is found.

| Rows | Source | Basis |
| --- | --- | --- |
| 266 rows of 33 carriers | The table of the current fleet in the carrier's article in Wikipedia, or in the article of its fleet, read on 31 December 2026. The `page` column has the page of each row, and the `source` column says which aircraft and which configuration the row is. `aircraft` is the carrier's count of aircraft of the type on that page. | S |
| 117 rows of the 3 kinds `network`, `lcc` and `ulcc` | The layouts that were in `internal/cabins/cabins.go` until 31 December 2026, with the source that each had there. A row with no source is the world's own. | S or E by row |

The column `divider` is `4/6` for an aircraft whose cabin in front has
the seats of the main cabin behind a divider that moves: 4 seats of a
row of 6 are sold there. The 12 rows are the Airbus narrow-bodies of
British Airways, Lufthansa and Air France. The business seats of such a
row are the seats with the divider as far back as the page has it, and
0 where the page has no figure. The rule and its pages are in the
comment of `cabins.Divider`.

How a row of a carrier was read:

- A type with 2 or more configurations has the configuration of the
  most aircraft, where the page has the count of each. Where it has not,
  the row is the first configuration that the page lists. The `source`
  column says which.
- Seats with more room for the legs are seats of the main cabin: the
  figures of the main cabin of KLM, United, American, Delta, Alaska and
  JetBlue have them.
- The front cabin of a narrow-body of a carrier of North America is in
  the `business` column. The pages call it first class.
- A cabin for which the page has no count has 0. Lufthansa's page has
  "var." for the business and economy cabins of its Airbus A320 family,
  and the pages of Air France and Turkish Airlines have no count for
  business on some short-haul types. Each such aircraft has 1 cabin of
  the seats of the page, or the divider of its row.
- 2 rows of British Airways have cabins that do not add to the total of
  the page: the Boeing 777-300ER has 8, 76, 40 and 132 seats and a total
  of 258, and the first Boeing 787-9 has 8, 37, 39 and 130 and a total
  of 215. The row has the cabins.
- The pages were read as text by a reader that gives the cells of a
  table in 1 line. A cell that 2 rows of the table share was placed by
  its position and by the sum of the row. 4 rows of 2 pages were read
  a second time: Emirates' Boeing 777-300ER and Airbus A380, and British
  Airways' 777-300ER and Airbus A320.
- No row was made for a type whose cells the reader could not place:
  American's Boeing 737 MAX 8, Air Canada's Airbus A321 and Delta's
  A321neo, which has 106 aircraft over 3 configurations and no count of
  each.

### `carrier-regions.csv`

The region of each of 566 carriers: `Region` of the country and the
time zone of the carrier's hub, in the schedule by the local clock and
in the schedule by the UTC clock as `worldc` compiled them on 31
December 2026. 9 designators have another hub in the 2 schedules, and
the row is of the schedule by the local clock. The table is the world's
own. `internal/cabins` reads it to give a carrier with no row for a type
the layout of its kind and its region.

### `airports.csv`

| Columns | Source | Basis |
| --- | --- | --- |
| `slot_tier` | The IATA Worldwide Airport Slot Guidelines list of coordinated airports, recalled, with a tier estimated from recorded slot trades: Heathrow pairs at 60 to 75 million dollars, Washington National at 5 to 6 million, LaGuardia at 2 to 4 million, Newark at 1.2 million. | E |
| `charges_sdr_per_passenger` | Jacobs, Review of Airport Charges 2024: the charges for a landing and a take-off divided by passengers, at 50 airports, as published in a note on the UK Civil Aviation Authority's site in 2025. | S |
| `mct_*` | Station standard minimum connecting times. P rows come from Ethiopian Airlines' public reproduction of the industry table and from carriers' transit pages. X rows are in IATA's SSIM chapter 8. The file that reservation systems use is OAG's or Cirium's, and it is licensed. | by row |

### `alliances.csv`

Members of Star Alliance, oneworld and SkyTeam on 18 November 2026, from
the alliances' member lists as Wikipedia reproduces them. Basis S.

## The tables of the world compiler

These files are in `data/` at the root of the repository, beside the
OpenFlights files. The compiler reads them only for the schedule by the
local clock (`worldc -clock local`).

| File | Source | Read |
| --- | --- | --- |
| `carrier-status.csv` | What became of each of the 518 carriers of the 2014 route file: flying, ceased, merged, unchecked or unknown, with the date, the successor and the page that says so in `source_url`. 104 rows are unchecked, and 93 of the flying rows rest only on a list that is out of date. | 30 December 2026 |
| `route-equipment.csv` | The 168 equipment codes of column 8 of `routes.dat`, each with the type of the world that flies its routes, the rule (T, F, R or X) and the count of its rows. The choices of rule R are the world's own. | 30 December 2026 |
| `t100-segments.csv`, `t100-aircraft.csv`, `t100-carriers.csv` | US Bureau of Transportation Statistics, T-100 Segment (All Carriers), July 2025 to June 2026: the rows of scheduled passenger service (class F) with departures and seats, summed over the 12 months by carrier, pair of airports and type of the world. `https://www.transtats.bts.gov/DL_SelectFields.aspx?gnoyr_VQ=FMG`. `scripts/t100_fetch.py` saves the monthly files in `data/bts/t100/`, which is not in the repository, and `scripts/t100_table.py` makes the 3 tables. | 30 December 2026 |
| `operators.csv` | The carriers that fly each of their flights for 1 other carrier, each row with the page that says so in `source_url`: Jazz and Air Canada rouge for Air Canada, from their articles in Wikipedia. The compiler reads it for an operator that `us-selling-carriers.csv` does not have. | 30 December 2026 |
| `us-selling-carriers.csv` | The same bureau's Marketing Carrier On-Time Performance record of November 2025: the flights that 1 carrier flew for another, by operator, pair of airports and selling carrier. `scripts/selling_bts.py` makes it from the monthly file that `scripts/taxi_bts.py` reads. | 30 December 2026 |

The T-100 table and the on-time record are works of the United States
government and are in the public domain. The 3 T-100 files have
2,253,282, 3,109 and 8,994 bytes, and the table of the selling carriers
71,315.

## Numbers in the code

Each package that uses a constant from research says where it comes from
in its comments. The research notes are in
[docs/research](../../docs/research/README.md). The main constants are:

| Package | Number | Source |
| --- | --- | --- |
| `internal/fuel` | Mean reversion and volatility of the price process | Fitted to the EIA series above. A test fits them again from the embedded data. |
| `internal/fuel` | Regional differentials | IATA's weekly jet fuel price monitor for 3 weeks of 2026, against the Gulf Coast price for the same weeks. Estimates outside the United States. |
| `internal/market` | Willingness to pay and the disutility of each fare restriction | The passenger choice model of the MIT PODS simulator, from Peter Belobaba's lectures for MIT course 16.75J (2006). |
| `internal/tariff` | The level of fares by distance | A straight line fitted to the Consumer Airfare Report files above: 153.00 dollars plus 7.74 cents a mile. A test in `internal/fill` fills a US world and holds what travellers paid within 3 per cent of it. |
| `internal/tariff` | Full fare over the lowest regular fare | 3.6, inside the range of 3.3 to 4.1 in Belobaba's lectures. |
| `internal/market` | The seats that the airlines fly in each month, over the mean day of the year | US Bureau of Transportation Statistics, T-100 Segment (All Carriers), July 2025 to June 2026, the rows of scheduled passenger service: 3,777,161 seats on the mean day, 0.898 of that in January and 1.077 in July. `scripts/t100_months.py` works the 12 factors out from the monthly files. A test in `internal/market` holds them to the seats of each month. |
| `internal/sim` | How the count of a market's travellers answers to a fuel part that each carrier carries | -0.8, the elasticity at the level of a country in InterVISTAS for IATA, Estimating Air Travel Demand Elasticities (2007). The study has -0.6 for a group of countries and -1.4 for 1 route. |
| `internal/sim`, `internal/growth` | How a carrier's share answers to its fares against its rivals' | 0.8, an estimate between the route and national elasticities in InterVISTAS for IATA, Estimating Air Travel Demand Elasticities (2007). |
| `internal/pricing` | How fast and how far a carrier matches a fare change | Borenstein's account of the ATPCO case, FareCompare's counts of attempted fare increases 2007 to 2014, and the court records of United States v. AMR and Spirit v. Northwest. |
| `internal/distribution` | Booking fees and commissions | US court findings in US Airways v. Sabre and United States v. Sabre, GAO-03-749, Amadeus and Sabre annual reports, IATA's payment figures for 2025. |
| `internal/distribution` | What an agency earns | The incentive is 50 per cent of the booking fee: Sabre's cost of revenue for each booking in 2022 to 2024, and Amadeus's cost of revenue as a share of its air distribution revenue in 2023. A direct connection costs the carrier 15 per cent of the fee and 2 dollars to the agency, from the record of United States v. Sabre. A travel agent's fee of 25 dollars is from the report of the National Commission to Ensure Consumer Information and Choice in the Airline Industry (2002). The other fees and the agencies themselves are invented. |
| `internal/partners` | Service charges between carriers | 9 per cent is the default of the multilateral interline agreement, from one vendor's glossary. 6 per cent inside an alliance is inside the usual 5 to 7 per cent of a special prorate agreement. 7 per cent on a codeshare is an estimate. |
| `internal/partners` | Joint ventures | The US Department of Transportation's immunity orders and the European Commission's decisions, recalled. |
| `internal/growth` | Share of a market from share of flights | Wei and Hansen, Transportation Research Part E (2005). Button and Drexler (2005) found a weaker curve. The exponent 1.2 is an estimate between them. |
| `internal/growth` | Stimulation and incumbents' response at entry | Beckenstein and Campbell (2017): demand up 28 per cent in 109 markets. Goolsbee and Syverson, Quarterly Journal of Economics (2008): fares down 21 per cent at entry. Brueckner, Lee and Singer (2013). |
| `internal/growth` | Time for a new route to fill | Spirit Airlines v. Northwest Airlines (6th Cir. 2005): a load factor of 64 per cent in January 1996 and 88.5 in June. |
| `internal/growth` | Block hours a day by kind of carrier | US Form 41 for 2019 through the MIT Airline Data Project. |
| `internal/sim` | Opening cash | 18 per cent of a year's revenue. The annual reports of the 4 largest US carriers for 2019 give 13 to 23 per cent, recalled. An estimate. |
| `internal/dayplan` | Notice a flight needs to take an earlier slot | EUROCONTROL's ATFCM Users Manual. |
| `internal/airport` | En-route charge formula and unit rates | EUROCONTROL's Central Route Charges Office. |
