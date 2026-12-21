package knowledge

import (
	"context"
	"errors"
	"time"

	app "github.com/StephenQiu30/apelles/backend/internal/agent/application/knowledge"
	"github.com/StephenQiu30/apelles/backend/internal/creation"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

type IndexJobs struct{ Pool *pgxpool.Pool }

func (s IndexJobs) Reconcile(ctx context.Context, versions []creation.IndexVersion) error {
	ws, ip, src, ver := []string{}, []string{}, []string{}, []string{}
	for _, v := range versions {
		ws = append(ws, v.WorkspaceID)
		ip = append(ip, v.IPID)
		src = append(src, v.SourceID)
		ver = append(ver, v.SourceVersionID)
	}
	const manifest = "SELECT * FROM unnest($1::text[],$2::text[],$3::text[],$4::text[]) AS m(ws,ip,src,ver)"
	return pgx.BeginFunc(ctx, s.Pool, func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `INSERT INTO production_evidence_indexes AS j (workspace_id,ip_id,source_id,version_id,config,state)
SELECT ws,ip,src,ver,$5,'processing' FROM (`+manifest+`) m
ON CONFLICT(workspace_id,ip_id,source_id,version_id,config) DO UPDATE SET state='processing',attempts=0,retry_at=now() WHERE j.state='removing'`,
			ws, ip, src, ver, app.IndexConfig)
		if err != nil {
			return err
		}
		_, err = tx.Exec(ctx, `UPDATE production_evidence_indexes j SET state='removing',attempts=0,retry_at=now()
WHERE state!='removing' AND (config!=$5 OR NOT EXISTS(SELECT 1 FROM (`+manifest+`) m
WHERE (m.ws,m.ip,m.src,m.ver)=(j.workspace_id,j.ip_id,j.source_id,j.version_id)))`, ws, ip, src, ver, app.IndexConfig)
		return err
	})
}

const versionWhere = " WHERE workspace_id=$1 AND ip_id=$2 AND source_id=$3 AND version_id=$4 AND config=$5"

func (s IndexJobs) Next(ctx context.Context, perform func(context.Context, app.IndexJob) error) (bool, error) {
	var found bool
	err := pgx.BeginFunc(ctx, s.Pool, func(tx pgx.Tx) error {
		var job app.IndexJob

		err := tx.QueryRow(ctx, `SELECT workspace_id,ip_id,source_id,version_id,state,config FROM production_evidence_indexes
WHERE state!='ready' AND retry_at<=now() ORDER BY retry_at,workspace_id,ip_id,source_id,version_id LIMIT 1 FOR UPDATE SKIP LOCKED`).Scan(&job.WorkspaceID, &job.IPID, &job.SourceID, &job.SourceVersionID, &job.State, &job.Config)
		if errors.Is(err, pgx.ErrNoRows) {
			return nil
		}
		if err != nil {
			return err
		}
		found = true
		args := []any{job.WorkspaceID, job.IPID, job.SourceID, job.SourceVersionID, job.Config}
		jobCtx, cancel := context.WithTimeout(ctx, 15*time.Second)
		defer cancel()
		switch workErr := perform(jobCtx, job); {
		case workErr != nil:
			_, err = tx.Exec(ctx, `UPDATE production_evidence_indexes SET state=CASE WHEN state='removing' THEN state ELSE 'failed' END,
attempts=attempts+1,retry_at=now()+interval '5 seconds'*least(60,attempts+1)`+versionWhere, args...)
		case job.State == "removing":
			_, err = tx.Exec(ctx, "DELETE FROM production_evidence_indexes"+versionWhere, args...)
		default:
			_, err = tx.Exec(ctx, "UPDATE production_evidence_indexes SET state='ready',attempts=0"+versionWhere, args...)
		}
		return err
	})
	return found, err
}
func (s IndexJobs) States(ctx context.Context, scope app.ProductionScope) (map[string]string, error) {
	rows, err := s.Pool.Query(ctx, "SELECT source_id,version_id,state FROM production_evidence_indexes WHERE workspace_id=$1 AND ip_id=$2 AND config=$3", scope.WorkspaceID, scope.IPID, app.IndexConfig)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]string{}
	for rows.Next() {
		v := creation.IndexVersion{WorkspaceID: scope.WorkspaceID, IPID: scope.IPID}
		var state string
		if err := rows.Scan(&v.SourceID, &v.SourceVersionID, &state); err != nil {
			return nil, err
		}
		out[app.IndexKey(v)] = state
	}
	return out, rows.Err()
}
func (s IndexJobs) Retry(ctx context.Context, v creation.IndexVersion) error {
	_, err := s.Pool.Exec(ctx, "UPDATE production_evidence_indexes SET state='processing',retry_at=now()"+versionWhere+" AND state='failed'", v.WorkspaceID, v.IPID, v.SourceID, v.SourceVersionID, app.IndexConfig)
	return err
}
