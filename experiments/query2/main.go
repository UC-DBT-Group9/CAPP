package main

import (
	"log"
	"time"

	"encoding/csv"
	"os"
	"strconv"

	kv "github.com/UC-DBT-Group9/CAPP/internal"
)

func main() {
	// KV server config and ports
	storageWorkerConfigs := []kv.KVStorageWorkerConfig{{RPCServerPort: ":6789"}}
	server, err := kv.NewKVServer(storageWorkerConfigs)
	if err != nil {
		log.Fatal("Connect error:", err)
	}

	// lineitem.csv columns for csv reading
	schema, err := kv.NewSchema("lineitem", []kv.Attribute{
		{Name: "l_orderkey", DataType: kv.DataTypeInt, Required: true},
		{Name: "l_partkey", DataType: kv.DataTypeInt, Required: true},
		{Name: "l_suppkey", DataType: kv.DataTypeInt, Required: true},
		{Name: "l_linenumber", DataType: kv.DataTypeInt, Required: true},
		{Name: "l_quantity", DataType: kv.DataTypeInt, Required: true},
		{Name: "l_extendedprice", DataType: kv.DataTypeFloat, Required: true},
		{Name: "l_discount", DataType: kv.DataTypeFloat, Required: true},
		{Name: "l_tax", DataType: kv.DataTypeFloat, Required: true},
		{Name: "l_returnflag", DataType: kv.DataTypeString, Required: true},
		{Name: "l_linestatus", DataType: kv.DataTypeString, Required: true},
		{Name: "l_shipdate", DataType: kv.DataTypeString, Required: true},
		{Name: "l_commitdate", DataType: kv.DataTypeString, Required: true},
		{Name: "l_receiptdate", DataType: kv.DataTypeString, Required: true},
		{Name: "l_shipinstruct", DataType: kv.DataTypeString, Required: true},
		{Name: "l_shipmode", DataType: kv.DataTypeString, Required: true},
		{Name: "l_comment", DataType: kv.DataTypeString, Required: true},
	})

	if err != nil {
		log.Fatal("Error with schema:", err)
	}

	// Retrieve lineitem data from csv file and put it in object
	csvFromFile, err := kv.CSVObjFromFile("internal/testdata/lineitem_truncated.csv",
		*schema,
		kv.CSVOpts{HasHeader: false})

	if err != nil {
		log.Fatal("Error with retrieving csv file data::", err)
	}

	// Insert csv data into storage workers
	err = server.Put("lineitem.csv", *csvFromFile)
	if err != nil {
		log.Fatal("put error: ", err)
	}
	err = server.Put("lineitem_copy2.csv", *csvFromFile)
	if err != nil {
		log.Fatal("put error: ", err)
	}

	// Run query using planner
	// Write result to csv
	file, err := os.Create("experiment_results_query2_NEW.csv")

	if err != nil {
		log.Fatal("Could not create csv file: ", err)
	}

	defer file.Close()

	writer := csv.NewWriter(file)
	defer writer.Flush()

	err = writer.Write([]string{
		"PlanPolicy", "Query", "StorageCost",
		"TransferCost", "SelectScanCost",
		"SelectReturnCost", "Request", "TotalCost",
		"NumberOfRows", "PlanTime",
	})

	// Two hashmaps used for storing results to get Oracle answers
	pushdownHash := make(map[int]kv.UsageCost)
	pullHash := make(map[int]kv.UsageCost)

	planner := kv.NewPlanner(server, kv.CAPP)
	for i := 0; i <= 50000; i += 50 {
		// Build query
		predOrderKey := kv.Binary(kv.OpLT, kv.Field("l_orderkey"), kv.Literal(kv.IntValue(int64(i))))
		predReturnFlag := kv.Binary(kv.OpEq, kv.Field("l_returnflag"), kv.Literal(kv.StringValue("N")))
		predLineStatus := kv.Binary(kv.OpEq, kv.Field("l_linestatus"), kv.Literal(kv.StringValue("O")))

		pred1 := kv.Binary(kv.OpAnd, predOrderKey, predReturnFlag)
		pred2 := kv.Binary(kv.OpAnd, predReturnFlag, predLineStatus)
		pred := kv.Binary(kv.OpAnd, pred1, pred2)
		// Execute query on planner
		start := time.Now()
		before, _ := server.GetUsage()

		plan, err := planner.Plan(kv.LimitNode{
			NumRows: 50000,
			Input: kv.ProjectNode{
				Attributes: []string{"l_orderkey",
					"l_partkey",
					"l_suppkey",
					"l_linenumber",
					"l_quantity",
					"l_extendedprice",
					"l_discount",
					"l_tax",
					"l_returnflag",
					"l_linestatus",
					"l_shipdate",
					"l_commitdate",
					"l_receiptdate",
					"l_shipinstruct",
					"l_shipmode",
					"l_comment"},
				Input: kv.FilterNode{
					Predicate: pred,
					Input:     kv.TableScanNode{Source: "lineitem.csv"},
				},
			},
		}, kv.CAPP)

		if err != nil {
			log.Fatal("plan error: ", err)
		}

		// Collect results
		_, tuples, err := plan.Execute()
		if err != nil {
			log.Fatal("query error: ", err)
		}

		end := time.Now()
		elapsed := end.Sub(start)

		after, err := server.GetUsage()
		cost := after.Since(before).Cost(kv.DefaultRates())

		// Store results on csv
		if err != nil {
			log.Fatal("error writing to csv: ", err)
		}

		// Create string slice ([] string for new row)
		row := []string{
			"CAPP",
			"orderids Less Than: " + strconv.FormatInt(int64(i), 10) + "AND returnflag equals N AND linestatus equals O",
			strconv.FormatFloat(cost.Storage, 'f', -1, 64),
			strconv.FormatFloat(cost.Transfer, 'f', -1, 64),
			strconv.FormatFloat(cost.SelectScan, 'f', -1, 64),
			strconv.FormatFloat(cost.SelectReturn, 'f', -1, 64),
			strconv.FormatFloat(cost.Requests, 'f', -1, 64),
			strconv.FormatFloat(cost.Total, 'f', -1, 64),
			strconv.Itoa(len(tuples)),
			elapsed.String(),
		}

		writer.Write(row)
		if err != nil {
			log.Fatal("error writing to csv: ", err)
		}

	}

	// Collect for NeverPushdown policy
	for i := 0; i <= 50000; i += 50 {
		// Build query
		predOrderKey := kv.Binary(kv.OpLT, kv.Field("l_orderkey"), kv.Literal(kv.IntValue(int64(i))))
		predReturnFlag := kv.Binary(kv.OpEq, kv.Field("l_returnflag"), kv.Literal(kv.StringValue("N")))
		predLineStatus := kv.Binary(kv.OpEq, kv.Field("l_linestatus"), kv.Literal(kv.StringValue("O")))

		pred1 := kv.Binary(kv.OpAnd, predOrderKey, predReturnFlag)
		pred2 := kv.Binary(kv.OpAnd, predReturnFlag, predLineStatus)
		pred := kv.Binary(kv.OpAnd, pred1, pred2)

		// Execute query on planner
		start := time.Now()
		before, _ := server.GetUsage()

		plan, err := planner.Plan(kv.LimitNode{
			NumRows: 50000,
			Input: kv.ProjectNode{
				Attributes: []string{"l_orderkey",
					"l_partkey",
					"l_suppkey",
					"l_linenumber",
					"l_quantity",
					"l_extendedprice",
					"l_discount",
					"l_tax",
					"l_returnflag",
					"l_linestatus",
					"l_shipdate",
					"l_commitdate",
					"l_receiptdate",
					"l_shipinstruct",
					"l_shipmode",
					"l_comment"},
				Input: kv.FilterNode{
					Predicate: pred,
					Input:     kv.TableScanNode{Source: "lineitem.csv"},
				},
			},
		}, kv.NeverPushdown)

		if err != nil {
			log.Fatal("plan error: ", err)
		}

		// Collect results
		_, tuples, err := plan.Execute()
		if err != nil {
			log.Fatal("query error: ", err)
		}

		end := time.Now()
		elapsed := end.Sub(start)

		after, _ := server.GetUsage()
		cost := after.Since(before).Cost(kv.DefaultRates())

		pullHash[i] = cost

		// Store results on csv
		if err != nil {
			log.Fatal("error writing to csv: ", err)
		}

		// Create string slice ([] string for new row)
		row := []string{
			"NeverPushdown",
			"orderids Less Than: " + strconv.FormatInt(int64(i), 10) + "AND returnflag equals N AND linestatus equals O",
			strconv.FormatFloat(cost.Storage, 'f', -1, 64),
			strconv.FormatFloat(cost.Transfer, 'f', -1, 64),
			strconv.FormatFloat(cost.SelectScan, 'f', -1, 64),
			strconv.FormatFloat(cost.SelectReturn, 'f', -1, 64),
			strconv.FormatFloat(cost.Requests, 'f', -1, 64),
			strconv.FormatFloat(cost.Total, 'f', -1, 64),
			strconv.Itoa(len(tuples)),
			elapsed.String(),
		}

		writer.Write(row)
		if err != nil {
			log.Fatal("error writing to csv: ", err)
		}

	}

	// Collect for AlwaysPushdown policy
	for i := 0; i <= 50000; i += 50 {
		// Build query
		predOrderKey := kv.Binary(kv.OpLT, kv.Field("l_orderkey"), kv.Literal(kv.IntValue(int64(i))))
		predReturnFlag := kv.Binary(kv.OpEq, kv.Field("l_returnflag"), kv.Literal(kv.StringValue("N")))
		predLineStatus := kv.Binary(kv.OpEq, kv.Field("l_linestatus"), kv.Literal(kv.StringValue("O")))

		pred1 := kv.Binary(kv.OpAnd, predOrderKey, predReturnFlag)
		pred2 := kv.Binary(kv.OpAnd, predReturnFlag, predLineStatus)
		pred := kv.Binary(kv.OpAnd, pred1, pred2)

		// Execute query on planner
		start := time.Now()
		before, _ := server.GetUsage()

		plan, err := planner.Plan(kv.LimitNode{
			NumRows: 50000,
			Input: kv.ProjectNode{
				Attributes: []string{"l_orderkey",
					"l_partkey",
					"l_suppkey",
					"l_linenumber",
					"l_quantity",
					"l_extendedprice",
					"l_discount",
					"l_tax",
					"l_returnflag",
					"l_linestatus",
					"l_shipdate",
					"l_commitdate",
					"l_receiptdate",
					"l_shipinstruct",
					"l_shipmode",
					"l_comment"},
				Input: kv.FilterNode{
					Predicate: pred,
					Input:     kv.TableScanNode{Source: "lineitem.csv"},
				},
			},
		}, kv.AlwaysPushdown)

		if err != nil {
			log.Fatal("plan error: ", err)
		}

		// Collect results
		_, tuples, err := plan.Execute()
		if err != nil {
			log.Fatal("query error: ", err)
		}

		end := time.Now()
		elapsed := end.Sub(start)

		after, _ := server.GetUsage()
		cost := after.Since(before).Cost(kv.DefaultRates())

		pushdownHash[i] = cost

		// Store results on csv
		if err != nil {
			log.Fatal("error writing to csv: ", err)
		}

		// Create string slice ([] string for new row)
		row := []string{
			"AlwaysPushdown",
			"orderids Less Than: " + strconv.FormatInt(int64(i), 10) + "AND returnflag equals N AND linestatus equals O",
			strconv.FormatFloat(cost.Storage, 'f', -1, 64),
			strconv.FormatFloat(cost.Transfer, 'f', -1, 64),
			strconv.FormatFloat(cost.SelectScan, 'f', -1, 64),
			strconv.FormatFloat(cost.SelectReturn, 'f', -1, 64),
			strconv.FormatFloat(cost.Requests, 'f', -1, 64),
			strconv.FormatFloat(cost.Total, 'f', -1, 64),
			strconv.Itoa(len(tuples)),
			elapsed.String(),
		}

		writer.Write(row)
		if err != nil {
			log.Fatal("error writing to csv: ", err)
		}

	}

	// Calculate Oracle answer for comparison against CAPP and store in 2nd csv
	fileOracle, err := os.Create("experiment_results_query2_NEW_Oracle.csv")

	if err != nil {
		log.Fatal("Could not create csv file: ", err)
	}

	defer fileOracle.Close()

	writerOracle := csv.NewWriter(fileOracle)
	defer writerOracle.Flush()

	err = writerOracle.Write([]string{
		"NumberOfRows", "PlanRecommended",
	})
	for i := 0; i <= 50000; i += 50 {
		costPushDown := pushdownHash[i]
		costPull := pullHash[i]

		log.Println("Iteration: ")
		log.Println("Pushdown Cost: ", costPushDown.Total)
		log.Println("Pulldown Cost: ", costPull.Total)

		got := kv.Oracle(costPushDown, costPull).Strategy

		if got == kv.StrategyPushdown {
			rowOracle := []string{
				strconv.FormatInt(int64(i), 10),
				"AlwaysPushdown",
			}
			writerOracle.Write(rowOracle)
		}
		if got == kv.StrategyPull {
			rowOracle := []string{
				strconv.FormatInt(int64(i), 10),
				"NeverPushdown",
			}
			writerOracle.Write(rowOracle)
		}

		if err != nil {
			log.Fatal("error writing to csv: ", err)
		}
	}

}
