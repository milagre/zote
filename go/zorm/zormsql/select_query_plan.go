package zormsql

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"reflect"
	"strings"

	"4d63.com/collapsewhitespace"

	"github.com/milagre/zote/go/zelement/zclause"
	"github.com/milagre/zote/go/zelement/zsort"
	"github.com/milagre/zote/go/zfunc"
	"github.com/milagre/zote/go/zorm"
	"github.com/milagre/zote/go/zreflect"
	"github.com/milagre/zote/go/zsql"
)

// buildInnerJoinsForFieldPaths builds the joins needed in the inner query for WHERE clause field paths
func buildInnerJoinsForFieldPaths(r *queryer, mapping Mapping, startTable table, fieldPaths []string) ([]join, error) {
	joins := []join{}
	seenJoins := map[string]bool{} // Track which joins we've already added (leftTable.alias -> rightTable.alias)

	for _, path := range fieldPaths {
		if isSimpleField(path) {
			continue
		}

		err := navigateRelationPath(r.cfg, mapping, startTable, path, func(step relationStep) error {
			// Check if we've already added this join
			joinKey := fmt.Sprintf("%s->%s", step.leftTable.alias, step.rightTable.alias)
			if !seenJoins[joinKey] {
				seenJoins[joinKey] = true

				onPairs := zfunc.Map(zfunc.Pairs(step.relMapping.Columns), func(p zfunc.Pair[string, string]) [2]column {
					return [2]column{
						{
							table: step.leftTable,
							name:  p.Key,
						},
						{
							table: step.rightTable,
							name:  p.Value,
						},
					}
				})

				joins = append(joins, join{
					leftTable:  step.leftTable,
					rightTable: step.rightTable,
					onPairs:    onPairs,
				})
			}
			return nil
		})
		if err != nil {
			return nil, err
		}
	}

	return joins, nil
}

// ensureRelationsForFieldPaths ensures that all relations needed for dot-delimited field paths are included
func ensureRelationsForFieldPaths(r *queryer, mapping Mapping, relations zorm.Relations, fieldPaths []string) (zorm.Relations, error) {
	if relations == nil {
		relations = zorm.Relations{}
	}

	for _, path := range fieldPaths {
		if isSimpleField(path) {
			continue
		}

		currentRelations := relations
		err := navigateRelationPath(r.cfg, mapping, table{}, path, func(step relationStep) error {
			if _, exists := currentRelations[step.relationName]; !exists {
				currentRelations[step.relationName] = zorm.Relation{}
			}

			rel := currentRelations[step.relationName]
			if rel.Include.Relations == nil {
				rel.Include.Relations = zorm.Relations{}
			}
			currentRelations[step.relationName] = rel
			currentRelations = rel.Include.Relations
			return nil
		})
		if err != nil {
			return nil, fmt.Errorf("field path %s: %w", path, err)
		}
	}

	return relations, nil
}

func buildSelectQueryPlan(r *queryer, mapping Mapping, fields []string, relations zorm.Relations, clause zclause.Clause, sorts []zsort.Sort, limit int, offset int) (*selectQueryPlan, error) {
	innerPrimaryTable := table{
		name:  mapping.Table,
		alias: "target",
	}

	outerTable := table{
		alias: "inner",
	}

	outerPrimaryTable := table{
		name:  mapping.Table,
		alias: "$",
	}

	// Extract field paths from where clause and sort clauses, ensure necessary relations are included
	var fieldPaths []string
	if clause != nil {
		fieldPaths = append(fieldPaths, extractFieldPaths(clause)...)
	}
	if len(sorts) > 0 {
		fieldPaths = append(fieldPaths, extractFieldPathsFromSorts(sorts)...)
	}
	if len(fieldPaths) > 0 {
		var err error
		relations, err = ensureRelationsForFieldPaths(r, mapping, relations, fieldPaths)
		if err != nil {
			return nil, fmt.Errorf("ensuring relations for field paths: %w", err)
		}
	}

	// Structure
	str, err := mapping.mapStructure(outerPrimaryTable, "", fields, relations)
	if err != nil {
		return nil, fmt.Errorf("mapping select columns: %w", err)
	}

	primaryKey := str.primaryKey

	outerPrimaryKey := zfunc.Map(primaryKey, func(c column) column {
		return column{
			table: outerTable,
			name:  c.alias,
			alias: c.alias,
		}
	})

	innerPrimaryKey := zfunc.Map(outerPrimaryKey, func(c column) column {
		return column{
			table: innerPrimaryTable,
			name:  c.alias,
			alias: c.alias,
		}
	})

	// Inner joins - needed for WHERE clause and sort clauses that reference relations
	innerJoins := []join{}
	if len(fieldPaths) > 0 {
		innerJoins, err = buildInnerJoinsForFieldPaths(r, mapping, innerPrimaryTable, fieldPaths)
		if err != nil {
			return nil, fmt.Errorf("building inner joins for where/sort clauses: %w", err)
		}
	}

	// Outer joins
	outerJoins := []join{
		{
			leftTable:  outerTable,
			rightTable: outerPrimaryTable,
			onPairs: zfunc.Map(innerPrimaryKey, func(c column) [2]column {
				return [2]column{
					{
						table: outerTable,
						name:  c.alias,
					},
					{
						table: outerPrimaryTable,
						name:  c.name,
					},
				}
			}),
		},
	}

	var visit func(tbl table, s structure) error
	visit = func(tbl table, s structure) error {
		for _, f := range s.relations {
			rel, ok := s.getRelation(f)
			if !ok {
				return fmt.Errorf("%s", f)
			}

			j := join{
				leftTable:  tbl,
				rightTable: rel.structure.table,
				onPairs:    rel.onPairs,
				onWhere:    rel.onWhere,
			}

			// Render relation WHERE clause if present
			if rel.onWhere != nil && rel.relatedMapping != nil {
				visitor := &whereVisitor{
					driver:  r.conn.Driver(),
					table:   rel.structure.table,
					mapping: *rel.relatedMapping,
					cfg:     r.cfg,
				}
				w, v, err := visitor.Visit(rel.onWhere)
				if err != nil {
					return fmt.Errorf("visiting relation where for %s: %w", f, err)
				}
				j.onWhereSQL = w
				j.onWhereValues = v
			}

			outerJoins = append(outerJoins, j)

			err := visit(rel.structure.table, rel.structure)
			if err != nil {
				return fmt.Errorf("%s/%w", f, err)
			}
		}
		return nil
	}

	err = visit(outerPrimaryTable, str)
	if err != nil {
		return nil, fmt.Errorf("mapping select relations: %w", err)
	}

	// Order
	var order string
	var orders []string
	var orderValues []interface{}
	for _, s := range sorts {
		sv := sortVisitor{
			driver:  r.conn.Driver(),
			table:   innerPrimaryTable,
			mapping: mapping,
			cfg:     r.cfg,
		}

		order, vals, err := sv.Visit(s)
		if err != nil {
			return nil, fmt.Errorf("visiting sort: %w", err)
		}

		orders = append(orders, order)
		orderValues = append(orderValues, vals...)
	}
	if len(orders) > 0 {
		order = "ORDER BY " + strings.Join(orders, ", ")
	}

	// Where
	var where string
	var whereValues []interface{}
	if clause != nil {
		visitor := &whereVisitor{
			driver:  r.conn.Driver(),
			table:   innerPrimaryTable,
			mapping: mapping,
			cfg:     r.cfg,
		}
		w, v, err := visitor.Visit(clause)
		if err != nil {
			return nil, fmt.Errorf("visiting select where: %w", err)
		}
		if w != "" {
			where = "WHERE " + w
			whereValues = v
		}
	}

	return &selectQueryPlan{
		innerPrimaryTable: innerPrimaryTable,
		outerPrimaryTable: outerPrimaryTable,
		outerTable:        outerTable,

		innerPrimaryKey: innerPrimaryKey,
		outerPrimaryKey: outerPrimaryKey,

		innerJoins: innerJoins,
		outerJoins: outerJoins,

		structure: str,

		order:       order,
		orderValues: orderValues,
		where:       where,
		whereValues: whereValues,
		limit:       limit,
		offset:      offset,

		target: str.fullTarget(),
	}, nil
}

type selectQueryPlan struct {
	innerPrimaryTable table
	outerPrimaryTable table
	outerTable        table

	innerPrimaryKey []column
	outerPrimaryKey []column

	innerJoins []join
	outerJoins []join

	structure structure

	order       string
	orderValues []interface{}

	where       string
	whereValues []interface{}

	limit  int
	offset int

	target []interface{}
}

func (plan selectQueryPlan) process(targetList reflect.Value, rows *sql.Rows) error {
	modelPtrType := targetList.Type().Elem()

	var obj reflect.Value
	var count int
	var currentPrimaryKey string

	for rows.Next() {
		err := rows.Scan(plan.target...)
		if err != nil {
			return fmt.Errorf("scanning find result row: %w", err)
		}

		isNew := false
		newPrimaryKey, err := json.Marshal(plan.structure.primaryKeyTarget)
		if err != nil {
			return fmt.Errorf("creating find primary slug: %w", err)
		}

		if count == 0 || string(newPrimaryKey) != currentPrimaryKey {
			isNew = true
			obj = reflect.New(modelPtrType.Elem()).Elem()
		}
		currentPrimaryKey = string(newPrimaryKey)

		plan.load(obj)

		if isNew {
			count++
			targetList.SetLen(count)
			targetList.Index(count - 1).Set(obj.Addr())
		}
	}

	// Post-process: sort to-many relations in memory
	for i := 0; i < targetList.Len(); i++ {
		obj := targetList.Index(i).Elem()
		if err := sortRelations(obj, plan.structure); err != nil {
			return fmt.Errorf("sorting relations: %w", err)
		}
	}

	return nil
}

// convertNullableValue converts a nullable scan value (sql.NullString, etc.) to its actual value
// Returns the value and whether it's valid (not NULL)
func convertNullableValue(nullableVal interface{}, targetType reflect.Type) (reflect.Value, bool) {
	val := reflect.ValueOf(nullableVal)
	if !val.IsValid() || val.IsNil() {
		return reflect.Zero(targetType), false
	}

	// Handle pointer to nullable type
	if val.Kind() == reflect.Ptr {
		val = val.Elem()
	}

	// Check if it's a sql.Null* type and if it's valid
	switch v := val.Interface().(type) {
	case sql.NullString:
		if !v.Valid {
			return reflect.Zero(targetType), false
		}
		// The fallback type for scan targets is NullString
		// Decode via sql.Scanner when supported (e.g. JSON in a string column). For type T
		// use *T for Scan; for *T use reflect.New(Elem()).
		switch targetType.Kind() {
		case reflect.Ptr:
			ptrVal := reflect.New(targetType.Elem())
			if scanner, ok := ptrVal.Interface().(sql.Scanner); ok {
				if err := scanner.Scan([]byte(v.String)); err != nil {
					return reflect.Zero(targetType), false
				}
				return ptrVal, true
			}
		default:
			pv := reflect.New(targetType)
			if scanner, ok := pv.Interface().(sql.Scanner); ok {
				if err := scanner.Scan([]byte(v.String)); err != nil {
					return reflect.Zero(targetType), false
				}
				return pv.Elem(), true
			}
		}
		strVal := reflect.ValueOf(v.String)
		if targetType.Kind() == reflect.Ptr {
			ptrVal := reflect.New(targetType.Elem())
			elemType := targetType.Elem()
			if strVal.Type().AssignableTo(elemType) {
				ptrVal.Elem().Set(strVal)
			} else if strVal.Type().ConvertibleTo(elemType) {
				ptrVal.Elem().Set(strVal.Convert(elemType))
			} else {
				ptrVal.Elem().Set(strVal)
			}
			return ptrVal, true
		}
		if strVal.Type().AssignableTo(targetType) {
			return strVal, true
		}
		if strVal.Type().ConvertibleTo(targetType) {
			return strVal.Convert(targetType), true
		}
		return strVal, true
	case sql.NullInt64:
		if !v.Valid {
			return reflect.Zero(targetType), false
		}
		// Convert to the target type
		elemType := targetType
		isPtr := false
		if targetType.Kind() == reflect.Ptr {
			elemType = targetType.Elem()
			isPtr = true
		}
		var intVal reflect.Value
		switch elemType.Kind() {
		case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
			intVal = reflect.ValueOf(v.Int64).Convert(elemType)
		case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64:
			intVal = reflect.ValueOf(uint64(v.Int64)).Convert(elemType)
		default:
			intVal = reflect.ValueOf(v.Int64).Convert(elemType)
		}
		if isPtr {
			ptrVal := reflect.New(elemType)
			ptrVal.Elem().Set(intVal)
			return ptrVal, true
		}
		return intVal, true
	case sql.NullFloat64:
		if !v.Valid {
			return reflect.Zero(targetType), false
		}
		elemType := targetType
		if targetType.Kind() == reflect.Ptr {
			elemType = targetType.Elem()
			floatVal := reflect.ValueOf(v.Float64).Convert(elemType)
			ptrVal := reflect.New(elemType)
			ptrVal.Elem().Set(floatVal)
			return ptrVal, true
		}
		return reflect.ValueOf(v.Float64).Convert(elemType), true
	case sql.NullBool:
		if !v.Valid {
			return reflect.Zero(targetType), false
		}
		elemType := targetType
		if targetType.Kind() == reflect.Ptr {
			elemType = targetType.Elem()
			boolVal := reflect.ValueOf(v.Bool).Convert(elemType)
			ptrVal := reflect.New(elemType)
			ptrVal.Elem().Set(boolVal)
			return ptrVal, true
		}
		return reflect.ValueOf(v.Bool).Convert(elemType), true
	case sql.NullTime:
		if !v.Valid {
			return reflect.Zero(targetType), false
		}
		elemType := targetType

		if targetType.Kind() == reflect.Ptr {
			elemType = targetType.Elem()
			dest := reflect.New(elemType)
			if scanner, ok := dest.Interface().(sql.Scanner); ok {
				if err := scanner.Scan(v.Time); err != nil {
					return reflect.Zero(targetType), false
				}

				return dest, true
			}

			timeVal := reflect.ValueOf(v.Time).Convert(elemType)
			ptrVal := reflect.New(elemType)
			ptrVal.Elem().Set(timeVal)
			return ptrVal, true
		}

		dest := reflect.New(elemType)
		if scanner, ok := dest.Interface().(sql.Scanner); ok {
			if err := scanner.Scan(v.Time); err != nil {
				return reflect.Zero(targetType), false
			}

			return dest.Elem(), true
		}

		return reflect.ValueOf(v.Time).Convert(elemType), true
	default:
		if targetType.Kind() == reflect.Ptr {
			if val.Kind() == reflect.Ptr {
				return val, true
			}
			return val.Addr(), true
		}
		if val.Kind() == reflect.Ptr {
			val = val.Elem()
		}

		// []byte from driver for string column: normalize to string so we can assign/convert to string or custom string types
		if val.Kind() == reflect.Slice && val.Type().Elem().Kind() == reflect.Uint8 {
			val = reflect.ValueOf(string(val.Bytes()))
		}

		// Convert when possible to support type aliases (e.g. type SomeEnum string)
		if val.Type().ConvertibleTo(targetType) {
			val = val.Convert(targetType)
		}

		return val, true
	}
}

// isNullableValueValid checks if a nullable scan value (sql.NullString, etc.) is valid (not NULL)
func isNullableValueValid(nullableVal interface{}) bool {
	val := reflect.ValueOf(nullableVal)
	if !val.IsValid() || val.IsNil() {
		return false
	}

	if val.Kind() == reflect.Ptr {
		val = val.Elem()
	}

	switch v := val.Interface().(type) {
	case sql.NullString:
		return v.Valid
	case sql.NullInt64:
		return v.Valid
	case sql.NullFloat64:
		return v.Valid
	case sql.NullBool:
		return v.Valid
	case sql.NullTime:
		return v.Valid
	default:
		// Not a nullable type, assume it's valid (regular pointer from primary table)
		return true
	}
}

// isPrimaryKeyNull checks if all primary key values in the target slice are NULL
func isPrimaryKeyNull(primaryKeyTarget []interface{}) bool {
	for _, pkVal := range primaryKeyTarget {
		if isNullableValueValid(pkVal) {
			return false
		}
	}
	return true
}

func (plan selectQueryPlan) loadStructure(structure structure, offset int, v reflect.Value) (int, error) {
	var err error

	for i, f := range append(structure.primaryKeyFields, structure.fields...) {
		field := v.FieldByName(f)
		targetVal := plan.target[i+offset]
		fieldType := field.Type()

		// Try to convert from nullable type
		convertedVal, valid := convertNullableValue(targetVal, fieldType)
		if valid {
			field.Set(convertedVal)
		} else {
			// NULL value - set to zero value (nil for pointers)
			field.Set(reflect.Zero(fieldType))
		}
	}

	offset += len(structure.fields) + len(structure.primaryKeyFields)

	for _, name := range structure.relations {
		f := v.FieldByName(name)

		if rel, ok := structure.toOneRelations[name]; ok {
			relPrimaryKeyOffset := offset
			relPrimaryKeyTarget := plan.target[relPrimaryKeyOffset : relPrimaryKeyOffset+len(rel.structure.primaryKeyTarget)]

			if isPrimaryKeyNull(relPrimaryKeyTarget) {
				// Skip loading null relation and advance offset past all relation columns (including nested relations)
				offset += len(rel.structure.fullTarget())
				continue
			}

			if f.IsNil() {
				t, _ := v.Type().FieldByName(name)
				empty := reflect.New(t.Type.Elem())
				f.Set(empty)
			}

			offset, err = plan.loadStructure(rel.structure, offset, f.Elem())
			if err != nil {
				return 0, fmt.Errorf("loading relation %s data: %w", f, err)
			}
		} else {
			rel, ok = structure.toManyRelations[name]
			if !ok {
				panic("invalid relation in select query plan structure")
			}

			// Check for NULL primary key before processing relation
			relPrimaryKeyOffset := offset
			relPrimaryKeyTarget := plan.target[relPrimaryKeyOffset : relPrimaryKeyOffset+len(rel.structure.primaryKeyTarget)]

			if isPrimaryKeyNull(relPrimaryKeyTarget) {
				// Skip loading null relation and advance offset past all relation columns (including nested relations)
				offset += len(rel.structure.fullTarget())
				continue
			}

			if f.IsNil() {
				t, _ := v.Type().FieldByName(name)
				f.Set(zreflect.MakeAddressableSliceOf(t.Type.Elem(), 0, 1))
			}

			newPrimaryKeyBytes, err := json.Marshal(rel.structure.primaryKeyTarget)
			if err != nil {
				return 0, fmt.Errorf("creating relation primary slug: %w", err)
			}
			newPrimaryKey := string(newPrimaryKeyBytes)

			// Every list a parent includes is joined against its others, so a child comes back
			// on as many rows as the others hold, and not always on consecutive ones. It is
			// matched by primary key among the children already in this parent's list.
			if rel.structure.loaded == nil {
				rel.structure.loaded = map[uintptr]map[string]int{}
			}
			parent := v.Addr().Pointer()
			loaded, ok := rel.structure.loaded[parent]
			if !ok {
				loaded = map[string]int{}
				rel.structure.loaded[parent] = loaded
			}

			var elem reflect.Value
			if i, ok := loaded[newPrimaryKey]; ok {
				elem = f.Index(i)
			} else {
				elem = reflect.New(f.Type().Elem().Elem())
				f.Set(reflect.Append(f, elem))
				loaded[newPrimaryKey] = f.Len() - 1
			}

			offset, err = plan.loadStructure(rel.structure, offset, elem.Elem())
			if err != nil {
				return 0, fmt.Errorf("loading relation %s data: %w", f, err)
			}

			structure.toManyRelations[name] = rel
		}

	}

	return offset, nil
}

func (plan selectQueryPlan) load(v reflect.Value) {
	plan.loadStructure(plan.structure, 0, v)
}

func (plan selectQueryPlan) query(driver zsql.Driver) (string, []interface{}) {
	outerColumns := strings.Join(
		zfunc.Map(
			plan.structure.fullColumns(),
			func(c column) string {
				return driver.EscapeTableColumn(c.table.alias, c.name)
			},
		),
		", ",
	)

	innerColumns := strings.Join(
		zfunc.Map(
			plan.innerPrimaryKey,
			func(c column) string {
				return fmt.Sprintf(
					"%s AS %s",
					driver.EscapeTableColumn(c.table.alias, c.name),
					driver.EscapeColumn(c.alias),
				)
			},
		),
		", ",
	)

	innerJoinsStr := strings.Join(zfunc.Map(
		plan.innerJoins,
		func(j join) string {
			return fmt.Sprintf(
				`LEFT OUTER JOIN %s AS %s ON (%s)`,
				driver.EscapeTable(j.rightTable.name),
				driver.EscapeTable(j.rightTable.alias),
				strings.Join(
					zfunc.Map(j.onPairs, func(cols [2]column) string {
						return fmt.Sprintf(
							"%s=%s",
							driver.EscapeTableColumn(
								cols[0].table.alias,
								cols[0].name,
							),
							driver.EscapeTableColumn(
								cols[1].table.alias,
								cols[1].name,
							),
						)
					}),
					" AND ",
				),
			)
		},
	), " ")

	var outerJoinWhereValues []interface{}
	outerJoins := strings.Join(zfunc.Map(
		plan.outerJoins,
		func(j join) string {
			onConditions := zfunc.Map(j.onPairs, func(cols [2]column) string {
				return fmt.Sprintf(
					"%s=%s",
					driver.EscapeTableColumn(
						cols[0].table.alias,
						cols[0].name,
					),
					driver.EscapeTableColumn(
						cols[1].table.alias,
						cols[1].name,
					),
				)
			})

			// Add relation WHERE clause to JOIN ON condition if present
			if j.onWhereSQL != "" {
				onConditions = append(onConditions, j.onWhereSQL)
				outerJoinWhereValues = append(outerJoinWhereValues, j.onWhereValues...)
			}

			return fmt.Sprintf(
				`LEFT OUTER JOIN %s AS %s ON (%s)`,
				driver.EscapeTable(j.rightTable.name),
				driver.EscapeTable(j.rightTable.alias),
				strings.Join(onConditions, " AND "),
			)
		},
	), " ")

	where := plan.where
	order := plan.order

	limit := fmt.Sprintf("LIMIT %d OFFSET %d", plan.limit, plan.offset)

	target := driver.EscapeTable(plan.innerPrimaryTable.name)
	targetAlias := driver.EscapeTable(plan.innerPrimaryTable.alias)
	outerAlias := driver.EscapeTable(plan.outerTable.alias)

	result := collapsewhitespace.String(fmt.Sprintf(`
		SELECT
			%s
		FROM (
			SELECT 
				%s
			FROM
				%s AS %s
			%s
			/*where*/ %s 
			/*order*/ %s
			/*limit*/ %s
		) AS %s
		%s
	`,
		outerColumns,
		innerColumns,
		target,
		targetAlias,
		innerJoinsStr,
		where,
		order,
		limit,
		outerAlias,
		outerJoins,
	))

	values := append(plan.whereValues, plan.orderValues...)
	values = append(values, outerJoinWhereValues...)

	return result, values
}
