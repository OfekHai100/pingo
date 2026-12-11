package reports

import (
	"time"

	"pinger/backend/internal/domain"
)

// ClassifyBucket returns the BucketClass for a bucket covering [start, end)
// given the current time now.
//
// future:      start >= now
// in_progress: start < now < end
// complete:    end <= now (adequate data is determined by the caller via
//
//	UpgradeBucketClass after computing the aggregate)
func ClassifyBucket(start, end, now time.Time) BucketClass {
	if !start.Before(now) {
		return BucketClassFuture
	}
	if end.After(now) {
		return BucketClassInProgress
	}
	return BucketClassComplete
}

// UpgradeBucketClass refines a BucketClassComplete bucket to no_data or
// collection_gap based on the observed sample count and coverage ratio.
// Non-complete buckets (future, in_progress) are returned unchanged.
//
// collectionGapMinCoverage is the minimum coverage ratio for the aggregate to be
// considered reliable. When sampleCount==0 the bucket is no_data regardless of
// coverage. When sampleCount>0 but coverageRatio<collectionGapMinCoverage the
// bucket is collection_gap.
func UpgradeBucketClass(base BucketClass, sampleCount int, coverageRatio, collectionGapMinCoverage float64) BucketClass {
	if base != BucketClassComplete {
		return base
	}
	if sampleCount == 0 {
		return BucketClassNoData
	}
	if coverageRatio < collectionGapMinCoverage {
		return BucketClassCollectionGap
	}
	return BucketClassComplete
}

// ClassifyPeriod returns the BucketClass for the full report period [start, end).
func ClassifyPeriod(start, end, now time.Time) BucketClass {
	return ClassifyBucket(start, end, now)
}

// startOfSundayWeek returns midnight on the Sunday that starts t's reporting week
// (weeks run Sunday→Saturday) in t's own location. DST-safe via AddDate.
// Delegates to domain.StartOfSundayWeek, the project's single canonical
// definition of "start of week" - see that function's doc comment.
func startOfSundayWeek(t time.Time) time.Time {
	return domain.StartOfSundayWeek(t)
}

// ReportingWeekNumber returns the Sunday-based week-of-year for t (weeks run
// Sunday→Saturday). Week 1 is the week containing January 1st. The result is
// computed in t's own location so callers should pass a timezone-localised time.
func ReportingWeekNumber(t time.Time) int {
	jan1 := time.Date(t.Year(), 1, 1, 0, 0, 0, 0, t.Location())
	sundayOfT := startOfSundayWeek(t)
	sundayOfJan1 := startOfSundayWeek(jan1)
	days := int(sundayOfT.Sub(sundayOfJan1).Hours()/24 + 0.5)
	return days/7 + 1
}
