# Voedger: Support int64 fields in where for GET /views

- URL: https://untill.atlassian.net/browse/AIR-5574
- ID: AIR-5574
- State: To Do
- Author: Daniil Solovyov
- Labels: none
- Assignees: Denis Gribanov
- Linked PRs/issues: parent AIR-5554 (Central metrics: wrong status for cancelled locations and ignored reseller/location filter)

## Description

GET /views skips int64 fields in where, so view.air.AllSalesMetrics ignores ResellerID and LocationID.
In the Voedger repository, add int64 support when building the read key and filtering rows. getKeys() · newFilter()
