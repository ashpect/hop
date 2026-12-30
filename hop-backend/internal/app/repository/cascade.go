package repository

import (
	"context"
	"fmt"
	"slices"
)

// The cascades of docs/internals.md, part 2, "Events that change
// requests": what follows when a resource or an action goes, a device stops
// answering, or a grant ends. Each runs inside the caller's transaction.

// live is the SQL for "a grant is live", on the table alias g.
const live = `(g.ended_at IS NULL AND g.used_at IS NULL AND (g.ends_at IS NULL OR g.ends_at > NOW()))`

// pending is the SQL for a request that has not run and may still: waiting,
// or allowed and not yet taken by its device. On the table alias r.
const pending = `(r.state = 'waiting' OR (r.state = 'allowed' AND r.sent_at IS NULL))`

// endAs ends the open grants g that match where: reason for a live one, and
// ran_out for one whose time or one run was already used up.
func endAs(ctx context.Context, ex execer, reason, where string, args ...any) (int64, error) {
	res, err := ex.ExecContext(ctx,
		`UPDATE grants g SET g.end_reason = IF(`+live+`, ?, 'ran_out'), g.ended_at = NOW()
		 WHERE g.ended_at IS NULL AND (`+where+`);`, append([]any{reason}, args...)...)
	if err != nil {
		return 0, fmt.Errorf("end grants: %w", err)
	}
	return res.RowsAffected()
}

// deny refuses the requests r that match where and have not run: reason is
// one of part 2's. A waiting one is decided now; an allowed one keeps its
// basis and the moment it was allowed. No device took it, so a question does
// not count.
func deny(ctx context.Context, ex execer, reason, where string, args ...any) error {
	_, err := ex.ExecContext(ctx,
		`UPDATE requests r SET r.state = 'denied', r.reason = ?, r.question_no = NULL, r.decided_at = COALESCE(r.decided_at, NOW())
		 WHERE `+pending+` AND (`+where+`);`, append([]any{reason}, args...)...)
	if err != nil {
		return fmt.Errorf("deny requests: %w", err)
	}
	return nil
}

// withhold keeps from the asker, for good, what the requests r that match
// where gave or may still give: a result nobody fetched yet, that of a run its
// device took, which goes on, and the file behind a download link. The result
// stays for the owner's Activity (decision 39), and what the owner asked of
// their own things stays theirs. Call it after deny, so that a request a device
// takes in the same moment is met by one of the two.
func withhold(ctx context.Context, ex execer, reason, where string, args ...any) error {
	where = `r.asker_id <> r.owner_id AND (` + where + `)`
	if _, err := ex.ExecContext(ctx,
		`UPDATE requests r SET r.reason = ?, r.told_at = NOW()
		 WHERE r.state IN ('allowed', 'ran') AND r.sent_at IS NOT NULL AND r.told_at IS NULL AND `+where+`;`,
		append([]any{reason}, args...)...); err != nil {
		return fmt.Errorf("withhold results: %w", err)
	}
	if _, err := ex.ExecContext(ctx,
		`DELETE f FROM result_files f JOIN requests r ON r.id = f.request_id WHERE `+where+`;`, args...); err != nil {
		return fmt.Errorf("withhold results: files: %w", err)
	}
	return nil
}

// failUnreachable fails the allowed requests r that match where and were not
// sent yet: their device cannot be reached (decision 38). Nothing ran, so a
// once grant one of them used is live again and the question does not count.
func failUnreachable(ctx context.Context, ex execer, where string, args ...any) error {
	_, err := ex.ExecContext(ctx,
		`UPDATE requests r LEFT JOIN grants g ON g.id = r.grant_id AND g.period = 'once'
		 SET r.state = 'failed', r.reason = 'unreachable', r.done_at = NOW(), r.question_no = NULL, g.used_at = NULL
		 WHERE r.state = 'allowed' AND r.sent_at IS NULL AND (`+where+`);`, args...)
	if err != nil {
		return fmt.Errorf("fail unreachable requests: %w", err)
	}
	return nil
}

// denyForChange refuses the requests of a resource that have not run, but for
// those of the actions in stays: the owner approved a change that makes another
// call of theirs, or drops them, and until the device registers it they would
// go out as the call of before. detail tells the owner so. Nothing is used up:
// a once grant is live again, until the registration ends it.
func denyForChange(ctx context.Context, ex execer, detail, resourceID string, stays []string) error {
	where, args := `r.resource_id = ?`, []any{detail, resourceID}
	if len(stays) > 0 {
		where += ` AND r.action NOT IN (` + placeholders(len(stays)) + `)`
		args = append(args, anys(stays)...)
	}
	_, err := ex.ExecContext(ctx,
		`UPDATE requests r LEFT JOIN grants g ON g.id = r.grant_id AND g.period = 'once'
		 SET r.state = 'denied', r.reason = 'changed', r.detail = ?, r.question_no = NULL,
		     r.decided_at = COALESCE(r.decided_at, NOW()), g.used_at = NULL
		 WHERE `+pending+` AND `+where+`;`, args...)
	if err != nil {
		return fmt.Errorf("deny requests for a change: %w", err)
	}
	return nil
}

// liveResourceIDs lists the live resources that match where.
func liveResourceIDs(ctx context.Context, ex execer, where string, args ...any) ([]string, error) {
	rows, err := ex.QueryContext(ctx, `SELECT id FROM resources WHERE gone_at IS NULL AND (`+where+`) FOR UPDATE;`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var ids []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		ids = append(ids, id)
	}
	return ids, rows.Err()
}

// goneResources takes resources off the list (02 open point 4): their
// requests that have not run are denied, what the others gave is withheld, and
// their grants end. Rules about them stay and answer nothing.
func goneResources(ctx context.Context, ex execer, ids []string) error {
	if len(ids) == 0 {
		return nil
	}
	in := `IN (` + placeholders(len(ids)) + `)`
	if _, err := ex.ExecContext(ctx, `UPDATE resources SET gone_at = NOW() WHERE gone_at IS NULL AND id `+in+`;`, anys(ids)...); err != nil {
		return fmt.Errorf("resources gone: %w", err)
	}
	if err := deny(ctx, ex, "gone", `r.resource_id `+in, anys(ids)...); err != nil {
		return fmt.Errorf("resources gone: %w", err)
	}
	if err := withhold(ctx, ex, "gone", `r.resource_id `+in, anys(ids)...); err != nil {
		return fmt.Errorf("resources gone: %w", err)
	}
	if _, err := endAs(ctx, ex, "gone", `g.resource_id `+in, anys(ids)...); err != nil {
		return fmt.Errorf("resources gone: %w", err)
	}
	return nil
}

// actionsGone deletes actions of a resource that its client dropped, and ends
// what was given on them, blocks too: a later action of that name is another
// one.
func actionsGone(ctx context.Context, ex execer, ownerID, resourceID string, names []string) error {
	if len(names) == 0 {
		return nil
	}
	if _, err := ex.ExecContext(ctx, `DELETE FROM actions WHERE resource_id = ? AND name IN (`+placeholders(len(names))+`);`,
		append([]any{resourceID}, anys(names)...)...); err != nil {
		return fmt.Errorf("actions gone: %w", err)
	}
	return endGiven(ctx, ex, "gone", ownerID, resourceID, names, `1 = 1`)
}

// endGiven ends what was given on actions of a resource: the active rules that
// name one and match which, whose values are more, their requests that have not
// run, denied with reason, and their grants. What ran is withheld for an action
// that is gone, not for one that makes another call now (PEN14). A rule with no
// action stays. The order is that of every cascade: rules, requests, grants. The
// owner's id is for the index on rules.
func endGiven(ctx context.Context, ex execer, reason, ownerID, resourceID string, names []string, which string, more ...any) error {
	if len(names) == 0 {
		return nil
	}
	in := `IN (` + placeholders(len(names)) + `)`
	args := append([]any{resourceID}, anys(names)...)
	if _, err := ex.ExecContext(ctx, `UPDATE rules SET status = 'revoked', revoked_at = NOW()
		 WHERE owner_id = ? AND resource_id = ? AND action `+in+` AND status = 'active' AND `+which+`;`, slices.Concat([]any{ownerID}, args, more)...); err != nil {
		return fmt.Errorf("end given: rules: %w", err)
	}
	if err := deny(ctx, ex, reason, `r.resource_id = ? AND r.action `+in, args...); err != nil {
		return fmt.Errorf("end given: %w", err)
	}
	if reason == "gone" {
		if err := withhold(ctx, ex, reason, `r.resource_id = ? AND r.action `+in, args...); err != nil {
			return fmt.Errorf("end given: %w", err)
		}
	}
	if _, err := endAs(ctx, ex, "gone", `g.resource_id = ? AND g.action `+in, args...); err != nil {
		return fmt.Errorf("end given: %w", err)
	}
	return nil
}

// endGrantsDenying ends the open grants that match where with reason, and
// first, with the reason revoked, denies the requests allowed on any that match
// that their device has not taken yet and withholds what the others gave (part
// 2, "A grant is revoked or ended by a rule"). It returns how many live grants
// it ended.
func endGrantsDenying(ctx context.Context, ex execer, reason, where string, args ...any) (int64, error) {
	// Not of the open ones only: makeGrant closes a grant whose time ran out.
	given := `r.grant_id IN (SELECT g.id FROM grants g WHERE ` + where + `)`
	if err := deny(ctx, ex, "revoked", `r.state = 'allowed' AND `+given, args...); err != nil {
		return 0, err
	}
	if err := withhold(ctx, ex, "revoked", given, args...); err != nil {
		return 0, err
	}
	var n int64
	if err := ex.QueryRowContext(ctx, `SELECT COUNT(*) FROM grants g WHERE `+live+` AND (`+where+`);`, args...).Scan(&n); err != nil {
		return 0, fmt.Errorf("count grants: %w", err)
	}
	if _, err := endAs(ctx, ex, reason, where, args...); err != nil {
		return 0, err
	}
	return n, nil
}
