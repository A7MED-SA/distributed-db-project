package main

import (
	"hash/fnv"
	"strconv"
)

// GetShard يحسب Hash لـ value معين ويرجع رقم الـ Worker (1, 2, 3)
// ده بيحدد **كل Row** فين هيتخزن
func GetShard(shardValue interface{}) int {
	var s string
	switch v := shardValue.(type) {
	case string:
		s = v
	case int:
		s = strconv.Itoa(v)
	case float64:
		s = strconv.FormatFloat(v, 'f', -1, 64)
	default:
		s = jsonString(v)
	}

	h := fnv.New32a()
	h.Write([]byte(s))
	hash := h.Sum32()

	// +1 عشان IDs تبدأ من 1 مش 0
	return int(hash%uint32(numWorkers)) + 1
}

// GetWorkerByID يجيب الـ Worker بالرقم
func GetWorkerByID(id int) *Worker {
	for i := range Workers {
		if Workers[i].ID == id && Workers[i].IsAlive {
			return &Workers[i]
		}
	}
	return nil
}

// GetReplicaID يرجع Replica لـ Worker معين
// ببساطة: الـ Worker اللي بعده (1→2, 2→3, 3→1)
func GetReplicaID(workerID int) int {
	return (workerID % numWorkers) + 1
}
