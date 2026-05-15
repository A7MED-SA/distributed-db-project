package main

import (
	"encoding/json"
	"log"
	"os"
	"path/filepath"
	"sync"
)

type TableInfo struct {
	TableName string
	ShardKey  string
}

type DatabaseInfo struct {
	DBName string
	Tables map[string]TableInfo
}

type Metadata struct {
	mu        sync.RWMutex
	Databases map[string]*DatabaseInfo
}

var meta = &Metadata{
	Databases: make(map[string]*DatabaseInfo),
}

var metaFile = resolveMetaFile()

func resolveMetaFile() string {
	execPath, err := os.Executable()
	if err == nil {
		dir := filepath.Dir(execPath)
		candidate := filepath.Join(dir, "..", "master-go", "db_metadata.json")
		abs, _ := filepath.Abs(candidate)
		return abs
	}
	abs, _ := filepath.Abs("master-go/db_metadata.json")
	return abs
}

func (m *Metadata) CreateDB(name string) {
	m.mu.Lock()
	m.Databases[name] = &DatabaseInfo{
		DBName: name,
		Tables: make(map[string]TableInfo),
	}
	m.mu.Unlock()
	m.Save()
}

func (m *Metadata) RegisterDB(name string) error {
	m.mu.Lock()
	if _, ok := m.Databases[name]; ok {
		m.mu.Unlock()
		return nil
	}
	m.Databases[name] = &DatabaseInfo{
		DBName: name,
		Tables: make(map[string]TableInfo),
	}
	m.mu.Unlock()
	m.Save()
	return nil
}

func (m *Metadata) DropDB(name string) {
	m.mu.Lock()
	delete(m.Databases, name)
	m.mu.Unlock()
	m.Save()
}

func (m *Metadata) DBExists(name string) bool {
	m.mu.RLock()
	defer m.mu.RUnlock()
	_, ok := m.Databases[name]
	return ok
}

func (m *Metadata) SetTable(dbName string, info TableInfo) {
	m.mu.Lock()
	if db, ok := m.Databases[dbName]; ok {
		db.Tables[info.TableName] = info
	}
	m.mu.Unlock()
	m.Save()
}

func (m *Metadata) GetTable(dbName, tableName string) (TableInfo, bool) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	if db, ok := m.Databases[dbName]; ok {
		info, ok := db.Tables[tableName]
		return info, ok
	}
	return TableInfo{}, false
}

func (m *Metadata) DropTable(dbName, tableName string) {
	m.mu.Lock()
	if db, ok := m.Databases[dbName]; ok {
		delete(db.Tables, tableName)
	}
	m.mu.Unlock()
	m.Save()
}

func (m *Metadata) GetShardKey(dbName, tableName string) string {
	info, ok := m.GetTable(dbName, tableName)
	if !ok {
		return ""
	}
	return info.ShardKey
}

func (m *Metadata) GetTableNames(dbName string) []string {
	m.mu.RLock()
	defer m.mu.RUnlock()
	if db, ok := m.Databases[dbName]; ok {
		names := make([]string, 0, len(db.Tables))
		for name := range db.Tables {
			names = append(names, name)
		}
		return names
	}
	return nil
}

func (m *Metadata) ListDBs() []string {
	m.mu.RLock()
	defer m.mu.RUnlock()
	names := make([]string, 0, len(m.Databases))
	for name := range m.Databases {
		names = append(names, name)
	}
	return names
}

func (m *Metadata) GetStatus() map[string]interface{} {
	m.mu.RLock()
	defer m.mu.RUnlock()

	dbs := make(map[string]map[string]TableInfo)
	for name, db := range m.Databases {
		tables := make(map[string]TableInfo)
		for tName, tInfo := range db.Tables {
			tables[tName] = tInfo
		}
		dbs[name] = tables
	}
	return map[string]interface{}{
		"databases": dbs,
		"workers":   Workers,
	}
}

func (m *Metadata) Save() {
	m.mu.RLock()
	data := make(map[string]DatabaseInfo)
	for name, db := range m.Databases {
		tables := make(map[string]TableInfo)
		for tName, tInfo := range db.Tables {
			tables[tName] = tInfo
		}
		data[name] = DatabaseInfo{DBName: name, Tables: tables}
	}
	m.mu.RUnlock()

	b, err := json.MarshalIndent(data, "", "  ")
	if err != nil {
		log.Printf("Failed to marshal metadata: %v", err)
		return
	}

	err = os.WriteFile(metaFile, b, 0644)
	if err != nil {
		log.Printf("Failed to save metadata: %v", err)
	}
}

func (m *Metadata) Load() {
	b, err := os.ReadFile(metaFile)
	if err != nil {
		if os.IsNotExist(err) {
			return
		}
		log.Printf("Failed to read metadata file: %v", err)
		return
	}

	var data map[string]DatabaseInfo
	err = json.Unmarshal(b, &data)
	if err != nil {
		log.Printf("Failed to parse metadata: %v", err)
		return
	}

	m.mu.Lock()
	m.Databases = make(map[string]*DatabaseInfo)
	for name, db := range data {
		m.Databases[name] = &DatabaseInfo{
			DBName: name,
			Tables: db.Tables,
		}
	}
	m.mu.Unlock()
	log.Printf("Loaded %d database(s) from metadata", len(data))
}
