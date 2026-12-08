# CDA Coop Compliance & Surplus Ledger

A CDA reporting calendar with reminders, a member share capital ledger, and a net surplus allocation and patronage refund calculator for Philippine cooperatives under the Philippine Cooperative Code of 2008 (RA 9520).

Part of [Open MSME](https://sreenivas-sadhu-prabhakara.github.io/openmsme/): free, open-source tools for micro and small businesses in India and the Philippines. Explainer: <https://sreenivas-sadhu-prabhakara.github.io/cda-coop-compliance-surplus-ledger/>

## What it does

- **Reporting calendar.** Each obligation for the fiscal year: the general assembly, the Cooperative Annual Progress Report, the audited financial statements, the social and performance audit reports, the list of officers and trainings, the refund payout, plus certificates with their own expiry dates. Each row shows its due date, days left and a traffic-light status, using reminder points you set (60/30/7 days by default). You mark a row filed with a date and a reference. You can download open due dates as an `.ics` file, with an alarm at each reminder point.
- **Share capital ledger.** Subscriptions, payments and withdrawals for each member, with OR or voucher references. Every entry is replayed against the member's history. Paid-up can never go above subscribed, and a withdrawal can never be larger than what was paid in. A back-dated entry that would break a later one is refused. You also get statements of account, totals, the paid-up ratio, and findings: members over the single-member holding limit, and members who have left with capital still on the ledger.
- **Net surplus allocation.** The statutory funds come off the top. The year's percentages are checked against the statutory bounds. The remainder is split between interest on share capital and patronage refunds at the general assembly's ratio, with an optional cap on the interest rate. Average paid-up capital is computed from the ledger. Each pool is shared by largest remainder, so member lines add up to the pool exactly. You can print the result or export it as CSV.

## Who it's for

Secretaries, treasurers and bookkeepers of primary cooperatives in the Philippines, especially agri, agrarian reform beneficiary, marketing and multi-purpose cooperatives. It suits those who keep their books on paper or spreadsheets.

## The named rules it implements

| Rule | Source | In the tool |
|---|---|---|
| Reserve fund ≥ 10% of net surplus; ≥ 50% in the first five years after registration | RA 9520, Art. 86 | Default and validated bound (editable). First five years worked out from the registration date; a straddling year counts as inside |
| Education and training fund ≤ 10%; half may go to a union or federation | RA 9520, Art. 86 | Default and validated cap; federation half shown separately (editable) |
| Community development fund ≥ 3% | RA 9520, Art. 86 | Default and validated floor (editable) |
| Optional fund ≤ 7% | RA 9520, Art. 86 | Default and validated cap (editable) |
| Remainder to interest on share capital (not above the normal rate of return) and patronage refunds | RA 9520, Art. 86 | ISC share of remainder and optional rate cap set by the user; refunds pro rata to patronage |
| Annual reports to the CDA within 120 days of calendar year end (CAPR, social audit, performance audit, audited FS, officers and trainings) | RA 9520, annual reports requirement | Five calendar rows marked as statutory |
| One member may hold at most 10% of share capital | RA 9520 | Capital finding, checked against total paid-up (editable) |
| Paid-up ≥ 25% of subscribed; minimum paid-up ₱15,000 | RA 9520 registration requirements | Capital findings (editable; check later CDA rules for your type of cooperative) |

Only Article 86 is cited by number. For the other provisions the tool names the requirement and not an article number.

## Install and run

Go 1.25 or later. Standard library only.

```sh
go build -o cda-coop-compliance-surplus-ledger .
./cda-coop-compliance-surplus-ledger                  # http://127.0.0.1:8080/
./cda-coop-compliance-surplus-ledger -addr 127.0.0.1:8135 -data ~/coop.json
go test ./...
```

Data is one JSON file (`-data`, default `./cda-coop-compliance-surplus-ledger-data.json`). It is written atomically with owner-only permissions. The tool binds to loopback and makes no outbound network calls. Writes from another site's origin, and non-JSON request bodies, are refused.

Layout: `internal/coop/` holds the pure domain logic and its tests (money, dates, ledger, allocation, calendar, iCalendar). `server.go` and `store.go` hold the JSON API and file store. `web/` is the embedded interface. `docs/` is the GitHub Pages explainer.

## Scope and accuracy

- **Money** is held in integer centavos and percentages in basis points. Every rounding is explicit (half away from zero), and pool sharing uses largest remainder. No floats touch pesos.
- **Average capital** is computed from **month-end paid-up balances** over the fiscal year. This is one common convention. By-laws that use a cut-off day or daily balances will give different figures.
- **Placeholders, labelled "check current rules":** the general assembly date (90 days after year end; your by-laws fix it), the payout date (150 days), the interest-on-capital share (30% of the remainder), and the switch that sends refunds earned on non-member business to the reserve fund (on by default). The 120-day report deadline runs from the end of the *calendar* year. If your fiscal year ends in another month, adjust each row's days.
- **Not included:** CDA fees or fines for late reports, tax computation or BIR filings, validity periods for the CDA Certificate of Compliance or the BIR Certificate of Tax Exemption (you type in the dates from your certificates), allocation of a net loss, the CDA's current online forms, member loans or savings deposits, and multi-user access.
- **No connections.** It files nothing and is connected to no CDA or BIR system. It knows only what you type in.
- **Not legal or accounting advice.** Confirm requirements with your CDA extension office and your CDA-accredited external auditor.

## License

MIT. See [LICENSE](LICENSE).
