# voedger: drop `max occurs` limitation for ODoc\ORecord

- URL: https://untill.atlassian.net/jira/browse/AIR-5387
- ID: AIR-5387
- State: in-progress
- Author: Denis Gribanov
- Labels: none
- Assignees: Denis Gribanov
- Parent: [AIR-1202: Extend limit of items per bill from 100 to 300](https://untill.atlassian.net/browse/AIR-1202)

## Why

Limitation of max CUDs in the reuest is dropped already: but limitation of cotainers according to schemas is not:

```
violated: ODoc «untill.pbill» container «pbill_item» has too many occurrences (167, maximum 100): validate error code 10 maximum occurs violated: ODoc «untill.pbill» container «sold_articles» has too many occurrences (165, maximum 100): validate error code 10
```

## What

* keep `occurs` in shcmas
* keep defaults for `occurs`
* drop checking whether amount of containers is exceeded or not
