# Cache finished GitHub Actions runs (#91)

## Decisions

- Store completed, attempt-scoped runs and jobs and the finished logs and annotations they identify. The latest-run alias and listings keep their validators and revalidate. A rerun can change the alias while the previous attempt stays immutable.
- Store cache entries in the platform cache directory using gh's path order and the `HOUND_CACHE_DIR` override. Scope responses by credential, request URL, and API version. Evict older entries when the disk cap is exceeded.
- Use the cached listing for the initial runs screen. The existing background poll revalidates it and updates rows while input stays live.
- Reuse the client's connection pool. Keep API requests serial and bound concurrent signed downloads. A primary or secondary rate limit prevents further requests during the backoff window.
- Keep REST for the measured workloads. Recheck GraphQL when a concrete batch can replace several remaining REST calls with the same results.

## Verification

- Compare fresh and repeat invocations against the same target on shux. Report wall time, HTTP calls, 304 responses, and direct disk hits. Sample one full two-minute interval per TUI launch.
- Verify the primary rate-limit headers on authenticated revalidation, with the same reset window. Other API requests in that window can also spend quota.
- Run the cache, rerun, and launch regression tests and the repository gates. Capture the same workload on the base and branch.

## References

- [GitHub REST best practices](https://docs.github.com/en/rest/using-the-rest-api/best-practices-for-using-the-rest-api)
- [GitHub REST rate limits](https://docs.github.com/en/rest/using-the-rest-api/rate-limits-for-the-rest-api)
- [GitHub REST pagination](https://docs.github.com/en/rest/using-the-rest-api/using-pagination-in-the-rest-api)
- [go-gh cache directory precedence](https://pkg.go.dev/github.com/cli/go-gh/v2/pkg/config#CacheDir)
