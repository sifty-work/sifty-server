package facts

import "strings"

func OfKind(kind Kind) (string, []any) {
	return `(SELECT vacancy, version, value FROM fact WHERE kind=?) f`, []any{string(kind)}
}

type WorkerVersion struct {
	Worker  string
	Version int
}

func AnalysedByAll(workers []WorkerVersion) (string, []any) {
	pairs := make([]string, len(workers))
	args := []any{string(Analysed)}
	for i, w := range workers {
		pairs[i] = "(?,?)"
		args = append(args, w.Worker, w.Version)
	}
	args = append(args, len(workers))
	return `(SELECT count(*) FROM fact f WHERE f.vacancy=v.id AND f.version=v.version AND f.kind=?
		      AND (f.worker, f.worker_version) IN (VALUES ` + strings.Join(pairs, ",") + `)) < ?`, args
}

func AnalysedMarker(worker string, version int) (string, []any) {
	return `COALESCE((SELECT a.value FROM fact a WHERE a.vacancy=v.id AND a.version=v.version AND a.kind='analysed' AND a.worker=? AND a.worker_version=?), '')`, []any{worker, version}
}

func NotAnalysedBy(worker string, version int) (string, []any) {
	return `NOT EXISTS (SELECT 1 FROM fact a WHERE a.vacancy=v.id AND a.version=v.version AND a.kind='analysed' AND a.worker=? AND a.worker_version=?)`, []any{worker, version}
}
