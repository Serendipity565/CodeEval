// export-seed captures all graded results from the database as a unified seed snapshot.
package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"log"
	"os"
	"strconv"
	"strings"
	"time"

	"codeeval/server/internal/config"
	"codeeval/server/internal/store"
	mysqlDriver "github.com/go-sql-driver/mysql"
	"gorm.io/driver/mysql"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

func parseUintCSV(raw string) ([]uint, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil, nil
	}
	parts := strings.Split(raw, ",")
	out := make([]uint, 0, len(parts))
	for _, part := range parts {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}
		n, err := strconv.ParseUint(part, 10, 64)
		if err != nil {
			return nil, fmt.Errorf("invalid uint %q: %w", part, err)
		}
		out = append(out, uint(n))
	}
	return out, nil
}

func main() {
	configPath := flag.String("config", "config.yaml", "backend configuration")
	excludeSubmissionsFlag := flag.String("exclude-submissions", "", "comma-separated submission IDs to skip")
	output := flag.String("output", "internal/store/fixtures/recorded_seed.json", "output file path")
	overwrite := flag.Bool("overwrite", false, "overwrite output file if it already exists")
	flag.Parse()

	excludeList, err := parseUintCSV(*excludeSubmissionsFlag)
	if err != nil {
		log.Fatal(err)
	}
	excludeSet := map[uint]bool{}
	for _, id := range excludeList {
		excludeSet[id] = true
	}

	cfg, err := config.Load(*configPath)
	if err != nil {
		log.Fatal(err)
	}
	dsn := mysqlDriver.NewConfig()
	dsn.User = cfg.Database.Username
	dsn.Passwd = cfg.Database.Password
	dsn.Net = "tcp"
	dsn.Addr = fmt.Sprintf("%s:%d", cfg.Database.Host, cfg.Database.Port)
	dsn.DBName = cfg.Database.Name
	dsn.ParseTime = true
	dsn.Loc = time.Local
	dsn.Timeout = 10 * time.Second
	dsn.ReadTimeout = 30 * time.Second
	dsn.WriteTimeout = 30 * time.Second

	db, err := gorm.Open(mysql.Open(dsn.FormatDSN()), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	if err != nil {
		log.Fatal("database connection failed")
	}
	sqlDB, err := db.DB()
	if err != nil {
		log.Fatal(err)
	}
	defer sqlDB.Close()

	data, err := store.ExportRecordedSeed(db, excludeSet)
	if err != nil {
		log.Fatal(err)
	}

	payload, err := json.MarshalIndent(data, "", "  ")
	if err != nil {
		log.Fatal(err)
	}
	flags := os.O_WRONLY | os.O_CREATE | os.O_EXCL
	if *overwrite {
		flags = os.O_WRONLY | os.O_CREATE | os.O_TRUNC
	}
	file, err := os.OpenFile(*output, flags, 0600)
	if err != nil {
		log.Fatal(err)
	}
	if _, err := file.Write(append(payload, '\n')); err != nil {
		file.Close()
		log.Fatal(err)
	}
	if err := file.Close(); err != nil {
		log.Fatal(err)
	}

	totalTests, totalSubs, totalAI, totalEnroll := 0, 0, 0, 0
	for _, c := range data.Courses {
		totalEnroll += len(c.Students)
	}
	for _, b := range data.Assignments {
		totalTests += len(b.Assignment.Tests)
		totalSubs += len(b.Submissions)
		for _, sub := range b.Submissions {
			if len(sub.AIDetection) > 0 {
				totalAI++
			}
		}
	}
	fmt.Printf("Exported seed v%d to %s: %d users, %d courses (%d enrollments), %d assignments (%d tests), %d submissions (%d AI detections)\n",
		data.Version, *output, len(data.Users), len(data.Courses), totalEnroll, len(data.Assignments), totalTests, totalSubs, totalAI)
}
