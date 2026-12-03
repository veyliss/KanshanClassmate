package repository

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"time"
)

type DailySummaryRecord struct {
	GoalID      string `json:"goal_id"`
	GoalTitle   string `json:"goal_title"`
	StepID      string `json:"step_id"`
	StepTitle   string `json:"step_title"`
	XPAwarded   int    `json:"xp_awarded"`
	CompletedAt string `json:"completed_at"`
}

type DailySummaryTask struct {
	GoalID       string `json:"goal_id"`
	GoalTitle    string `json:"goal_title"`
	StepID       string `json:"step_id"`
	StepTitle    string `json:"step_title"`
	StepPosition int    `json:"step_position"`
	StepCount    int    `json:"step_count"`
}

type DailySummary struct {
	Date           string               `json:"date"`
	Timezone       string               `json:"timezone"`
	TotalXP        int                  `json:"total_xp"`
	CompletedCount int                  `json:"completed_count"`
	Records        []DailySummaryRecord `json:"records"`
	NextTask       *DailySummaryTask    `json:"next_task"`
}

type dailySummaryRange struct {
	start time.Time
	end   time.Time
}

// Intersect the civil day with each actual fixed-offset segment. A skipped day
// has no intersections; adjoining segments of a 23/25-hour day merge together.
func dailySummaryRanges(date time.Time, location *time.Location) []dailySummaryRange {
	civilStart := time.Date(date.Year(), date.Month(), date.Day(), 0, 0, 0, 0, time.UTC)
	civilEnd := civilStart.AddDate(0, 0, 1)
	windowEnd := civilEnd.Add(24 * time.Hour)
	ranges := []dailySummaryRange{}
	for cursor := civilStart.Add(-24 * time.Hour); cursor.Before(windowEnd); {
		local := cursor.In(location)
		_, offset := local.Zone()
		_, zoneEnd := local.ZoneBounds()
		segmentEnd := windowEnd
		if !zoneEnd.IsZero() && zoneEnd.Before(segmentEnd) {
			segmentEnd = zoneEnd
		}
		if !segmentEnd.After(cursor) {
			// Go's POSIX extrapolation can return a 365-day year-end bound in a
			// leap year. That branch keeps this offset until the next UTC year.
			nextYear := time.Date(cursor.UTC().Year()+1, time.January, 1, 0, 0, 0, 0, time.UTC)
			segmentEnd = windowEnd
			if nextYear.Before(segmentEnd) {
				segmentEnd = nextYear
			}
		}
		start := civilStart.Add(-time.Duration(offset) * time.Second)
		end := civilEnd.Add(-time.Duration(offset) * time.Second)
		if start.Before(cursor) {
			start = cursor
		}
		if end.After(segmentEnd) {
			end = segmentEnd
		}
		if start.Before(end) {
			if last := len(ranges) - 1; last >= 0 && !start.After(ranges[last].end) {
				if end.After(ranges[last].end) {
					ranges[last].end = end
				}
			} else {
				ranges = append(ranges, dailySummaryRange{start, end})
			}
		}
		cursor = segmentEnd
	}
	return ranges
}

// date is a parsed UTC civil date; location is the caller's validated IANA zone.
func ReadDailySummary(ctx context.Context, db *sql.DB, userID string, date time.Time, location *time.Location) (DailySummary, error) {
	summary := DailySummary{Date: date.Format(time.DateOnly), Timezone: location.String(), Records: []DailySummaryRecord{}}
	ranges := dailySummaryRanges(date, location)
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return summary, err
	}
	defer tx.Rollback()

	if len(ranges) > 0 {
		predicates := make([]string, 0, len(ranges))
		args := []any{userID}
		for _, interval := range ranges {
			predicates = append(predicates, "(unixepoch(r.completed_at)>=? AND unixepoch(r.completed_at)<?)")
			args = append(args, interval.start.Unix(), interval.end.Unix())
		}
		rows, err := tx.QueryContext(ctx, `SELECT g.id,g.input,s.id,s.title,r.xp_awarded,
			strftime('%Y-%m-%dT%H:%M:%SZ',r.completed_at)
			FROM learning_records r JOIN learning_steps s ON s.id=r.step_id
			JOIN learning_goals g ON g.id=s.goal_id WHERE g.user_id=? AND (`+
			strings.Join(predicates, " OR ")+") ORDER BY julianday(r.completed_at) DESC,r.rowid DESC", args...)
		if err != nil {
			return summary, err
		}
		for rows.Next() {
			var record DailySummaryRecord
			if err := rows.Scan(&record.GoalID, &record.GoalTitle, &record.StepID, &record.StepTitle, &record.XPAwarded, &record.CompletedAt); err != nil {
				rows.Close()
				return summary, err
			}
			summary.Records = append(summary.Records, record)
			summary.TotalXP += record.XPAwarded
		}
		if err := rows.Err(); err != nil {
			rows.Close()
			return summary, err
		}
		if err := rows.Close(); err != nil {
			return summary, err
		}
	}
	summary.CompletedCount = len(summary.Records)

	summary.NextTask, err = readNextLearningTask(ctx, tx, userID)
	if err != nil {
		return summary, err
	}
	return summary, tx.Commit()
}

func readNextLearningTask(ctx context.Context, tx *sql.Tx, userID string) (*DailySummaryTask, error) {
	var next DailySummaryTask
	err := tx.QueryRowContext(ctx, `SELECT g.id,g.input,s.id,s.title,p.position,
		(SELECT COUNT(*) FROM path_version_steps all_steps WHERE all_steps.goal_id=g.id AND all_steps.version=g.path_version)
		FROM learning_goals g JOIN path_version_steps p ON p.goal_id=g.id AND p.version=g.path_version
		JOIN learning_steps s ON s.id=p.step_id
		LEFT JOIN learning_records r ON r.step_id=s.id
		WHERE g.user_id=? AND g.status='active' AND r.step_id IS NULL
		ORDER BY g.created_at DESC,g.rowid DESC,p.position LIMIT 1`, userID).
		Scan(&next.GoalID, &next.GoalTitle, &next.StepID, &next.StepTitle, &next.StepPosition, &next.StepCount)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &next, nil
}
