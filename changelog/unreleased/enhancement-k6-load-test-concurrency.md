Enhancement: Raise the concurrency settings in the k6 load test

The k6 load test started oCIS with the default concurrency settings. With the
default of 1, the service userlog falls behind the events of the test. In a
local test, about 5,000 of 15,500 events were not processed at the end. NATS
also sent many events again, because the service did not confirm them in 30
seconds.

The workflow `.github/workflows/k6-load-test.yml` now starts oCIS with these
settings:

- `FRONTEND_MAX_CONCURRENCY=3` sets 3 workers that auto-accept shares. The
  default is 1. Each worker starts the same number of go-routines again for the
  members of a group. In a local test, 10 made the requests about 70% slower,
  and 2 did not.
- `GRAPH_MAX_CONCURRENCY=20` is the default of oCIS. The workflow sets it, so
  that a change of the default does not change the test.
- `SHARING_USER_JSONCS3_MAX_CONCURRENCY=10` raises the parallel work of the
  share manager from 5 to 10.
- `STORAGE_USERS_OCIS_MAX_CONCURRENCY=10` and
  `STORAGE_USERS_S3NG_MAX_CONCURRENCY=10` raise the parallel work of the
  storage driver from the default of 5 to 10.
- `USERLOG_MAX_CONCURRENCY=10` raises the parallel work of the userlog service
  from the default of 1 to 10.

The step that reads the environment of the oCIS process now checks the new
settings too. The job fails when one of them is missing.

The results of the test are not comparable with earlier runs in Grafana. These
settings change what the test measures.

https://github.com/owncloud/ocis/pull/13653
