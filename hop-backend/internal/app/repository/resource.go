package repository

import (
	"context"
	"database/sql"
	"fmt"
	"time"

	"github.com/conscience-ai/netlayer/internal/app/db"
	"github.com/conscience-ai/netlayer/internal/app/types"
)

// ResourceRepository defines the interface for resource-related database operations
type ResourceRepository interface {
	AddResourceType(name string, ownerID *string) (*db.ResourceType, error)
	GetResourceTypeByID(id int) (*db.ResourceType, error)
	GetBuiltinResourceTypeByName(name string) (*db.ResourceType, error)
	GetResourceTypeInCatalog(ownerID, name string) (*db.ResourceType, error)
	GetResourceByOwnerAndType(ownerID string, resourceTypeID int) (*db.Resource, error)
	GetPermissionByTypeAndName(resourceTypeID int, name string) (*db.ResourcePermission, error)
	GetCatalogForUser(userID string) (types.Catalog, error)
	AddResourcePermission(resourceTypeID int, name string) (*db.ResourcePermission, error)
	GetResourcePermissionByID(id int) (*db.ResourcePermission, error)
	GetResourcePermissionsByResourceTypeID(resourceTypeID int) ([]*db.ResourcePermission, error)
	AddResource(id string, resourceTypeID int, ownerID string) (*db.Resource, error)
	GetResourceByID(id string) (*db.Resource, error)
	GetResourcesByOwnerID(ownerID string) ([]*db.Resource, error)
	EnsureDefaultResources(ownerID string) error
}

// resourceRepository implements ResourceRepository
type resourceRepository struct {
	conn *sql.DB
}

// NewResourceRepository creates a new resource repository
func NewResourceRepository(database *db.DB) ResourceRepository {
	return &resourceRepository{
		conn: database.Conn(),
	}
}

// AddResourceType creates a new resource type. ownerID nil = builtin (seeds
// use this); non-nil = a user-defined custom type. Shadowing checks (no
// duplicate of a builtin or of the owner's own types) belong to the service
// layer — UNIQUE(owner_id, name) can't enforce them across the NULL namespace.
func (r *resourceRepository) AddResourceType(name string, ownerID *string) (*db.ResourceType, error) {
	result, err := r.conn.ExecContext(
		context.Background(),
		`INSERT INTO resource_types (owner_id, name) VALUES (?, ?);`,
		ownerID, name,
	)
	if err != nil {
		return nil, err
	}

	id, err := result.LastInsertId()
	if err != nil {
		return nil, err
	}

	return r.GetResourceTypeByID(int(id))
}

// GetResourceTypeByID retrieves a resource type by ID from the database
func (r *resourceRepository) GetResourceTypeByID(id int) (*db.ResourceType, error) {
	row := r.conn.QueryRowContext(
		context.Background(),
		`SELECT id, owner_id, name, created_at FROM resource_types WHERE id = ?;`,
		id,
	)
	return scanResourceType(row)
}

// GetBuiltinResourceTypeByName looks a name up in the builtin namespace only
// (owner_id IS NULL). The catalog-aware lookup — builtins + a specific
// receiver's custom types — ships with the catalog query in the v1 repos work.
func (r *resourceRepository) GetBuiltinResourceTypeByName(name string) (*db.ResourceType, error) {
	row := r.conn.QueryRowContext(
		context.Background(),
		`SELECT id, owner_id, name, created_at
		 FROM resource_types WHERE owner_id IS NULL AND name = ?;`,
		name,
	)
	return scanResourceType(row)
}

// GetResourceTypeInCatalog resolves a type name within one user's catalog:
// the builtins plus that user's own custom types. Name matching is
// case-insensitive via the column collation (matters for mixed-case types).
// Returns ErrNotFound when the name isn't in the catalog.
func (r *resourceRepository) GetResourceTypeInCatalog(ownerID, name string) (*db.ResourceType, error) {
	row := r.conn.QueryRowContext(
		context.Background(),
		`SELECT id, owner_id, name, created_at
		 FROM resource_types
		 WHERE (owner_id IS NULL OR owner_id = ?) AND name = ?
		 ORDER BY owner_id IS NULL
		 LIMIT 1;`,
		ownerID, name,
	)
	rt, err := scanResourceType(row)
	if err == sql.ErrNoRows {
		return nil, ErrNotFound
	}
	return rt, err
}

// GetResourceByOwnerAndType finds the owner's concrete instance of a type —
// "Ashish's calendar row". Unique by schema. Returns ErrNotFound when the
// owner has no instance of that type.
func (r *resourceRepository) GetResourceByOwnerAndType(ownerID string, resourceTypeID int) (*db.Resource, error) {
	row := r.conn.QueryRowContext(
		context.Background(),
		`SELECT id, resource_type_id, owner_id, created_at
		 FROM resources WHERE owner_id = ? AND resource_type_id = ?;`,
		ownerID, resourceTypeID,
	)
	var res db.Resource
	var createdAtStr string
	if err := row.Scan(&res.ID, &res.ResourceTypeID, &res.OwnerID, &createdAtStr); err != nil {
		if err == sql.ErrNoRows {
			return nil, ErrNotFound
		}
		return nil, err
	}
	var err error
	res.CreatedAt, err = parseMySQLTime(createdAtStr)
	if err != nil {
		return nil, err
	}
	return &res, nil
}

// GetPermissionByTypeAndName resolves a verb for a type ("calendar" + "read"
// → permission row). Returns ErrNotFound when the type has no such verb.
func (r *resourceRepository) GetPermissionByTypeAndName(resourceTypeID int, name string) (*db.ResourcePermission, error) {
	row := r.conn.QueryRowContext(
		context.Background(),
		`SELECT id, resource_type_id, name
		 FROM resource_permissions WHERE resource_type_id = ? AND name = ?;`,
		resourceTypeID, name,
	)
	var rp db.ResourcePermission
	if err := row.Scan(&rp.ID, &rp.ResourceTypeID, &rp.Name); err != nil {
		if err == sql.ErrNoRows {
			return nil, ErrNotFound
		}
		return nil, err
	}
	return &rp, nil
}

// GetCatalogForUser returns everything one receiver can be asked for: the
// builtin taxonomy plus their own custom types, each with its verbs. This is
// what the parser classifies against and what the dashboard resources view
// renders. Types without any verb are excluded (nothing can be asked of
// them) — the INNER JOIN does that for free.
func (r *resourceRepository) GetCatalogForUser(userID string) (types.Catalog, error) {
	rows, err := r.conn.QueryContext(
		context.Background(),
		`SELECT rt.id, rt.name, rt.owner_id IS NOT NULL, rp.id, rp.name
		 FROM resource_types rt
		 JOIN resource_permissions rp ON rp.resource_type_id = rt.id
		 WHERE rt.owner_id IS NULL OR rt.owner_id = ?
		 ORDER BY rt.id, rp.id;`,
		userID,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var catalog types.Catalog
	for rows.Next() {
		var typeID, verbID int
		var typeName, verbName string
		var custom bool
		if err := rows.Scan(&typeID, &typeName, &custom, &verbID, &verbName); err != nil {
			return nil, err
		}
		if len(catalog) == 0 || catalog[len(catalog)-1].TypeID != typeID {
			catalog = append(catalog, types.CatalogEntry{TypeID: typeID, Type: typeName, Custom: custom})
		}
		last := &catalog[len(catalog)-1]
		last.Verbs = append(last.Verbs, types.CatalogVerb{ID: verbID, Name: verbName})
	}
	return catalog, rows.Err()
}

func scanResourceType(row *sql.Row) (*db.ResourceType, error) {
	var rt db.ResourceType
	var ownerID sql.NullString
	var createdAtStr string
	if err := row.Scan(&rt.ID, &ownerID, &rt.Name, &createdAtStr); err != nil {
		return nil, err
	}
	rt.OwnerID = nullableString(ownerID)
	var err error
	rt.CreatedAt, err = parseMySQLTime(createdAtStr)
	if err != nil {
		return nil, err
	}
	return &rt, nil
}

// AddResourcePermission creates a new resource permission in the database
func (r *resourceRepository) AddResourcePermission(resourceTypeID int, name string) (*db.ResourcePermission, error) {
	result, err := r.conn.ExecContext(
		context.Background(),
		`INSERT INTO resource_permissions (resource_type_id, name) VALUES (?,?);`,
		resourceTypeID, name,
	)
	if err != nil {
		return nil, err
	}

	id, err := result.LastInsertId()
	if err != nil {
		return nil, err
	}

	return &db.ResourcePermission{
		ID:             int(id),
		ResourceTypeID: resourceTypeID,
		Name:           name,
	}, nil
}

// GetResourcePermissionByID retrieves a resource permission by ID from the database
func (r *resourceRepository) GetResourcePermissionByID(id int) (*db.ResourcePermission, error) {
	row := r.conn.QueryRowContext(
		context.Background(),
		`SELECT id, resource_type_id, name FROM resource_permissions WHERE id = ?;`,
		id,
	)
	var rp db.ResourcePermission
	err := row.Scan(&rp.ID, &rp.ResourceTypeID, &rp.Name)
	if err != nil {
		return nil, err
	}
	return &rp, nil
}

// GetResourcePermissionsByResourceTypeID retrieves all resource permissions for a given resource type
func (r *resourceRepository) GetResourcePermissionsByResourceTypeID(resourceTypeID int) ([]*db.ResourcePermission, error) {
	rows, err := r.conn.QueryContext(
		context.Background(),
		`SELECT id, resource_type_id, name FROM resource_permissions WHERE resource_type_id = ?;`,
		resourceTypeID,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var permissions []*db.ResourcePermission
	for rows.Next() {
		var rp db.ResourcePermission
		err := rows.Scan(&rp.ID, &rp.ResourceTypeID, &rp.Name)
		if err != nil {
			return nil, err
		}
		permissions = append(permissions, &rp)
	}

	if err = rows.Err(); err != nil {
		return nil, err
	}

	return permissions, nil
}

// AddResource creates a new resource in the database. created_at is left to
// the column default — passing time.Now() would be written as UTC by the
// driver while CURRENT_TIMESTAMP columns use the session timezone.
func (r *resourceRepository) AddResource(id string, resourceTypeID int, ownerID string) (*db.Resource, error) {
	_, err := r.conn.ExecContext(
		context.Background(),
		`INSERT INTO resources (id, resource_type_id, owner_id) VALUES (?,?,?);`,
		id, resourceTypeID, ownerID,
	)
	if err != nil {
		return nil, err
	}

	// Fetch the created resource to get the actual created_at timestamp
	return r.GetResourceByID(id)
}

// GetResourceByID retrieves a resource by ID from the database
func (r *resourceRepository) GetResourceByID(id string) (*db.Resource, error) {
	row := r.conn.QueryRowContext(
		context.Background(),
		`SELECT id, resource_type_id, owner_id, created_at FROM resources WHERE id = ?;`,
		id,
	)
	var res db.Resource
	var createdAtStr string
	err := row.Scan(&res.ID, &res.ResourceTypeID, &res.OwnerID, &createdAtStr)
	if err != nil {
		return nil, err
	}
	// Parse the MySQL timestamp string to time.Time
	res.CreatedAt, err = time.Parse("2006-01-02 15:04:05", createdAtStr)
	if err != nil {
		// Try alternative format with microseconds
		res.CreatedAt, err = time.Parse("2006-01-02 15:04:05.000000", createdAtStr)
		if err != nil {
			return nil, fmt.Errorf("failed to parse created_at: %v", err)
		}
	}
	return &res, nil
}

// EnsureDefaultResources creates the missing resources rows for every builtin
// type for one user. Called at registration so a new user immediately "has"
// calendar/file/reminder/notes/contacts; idempotent (the boot-time
// db.PopulateDefaultUserResources backfill uses the same shape for all users).
func (r *resourceRepository) EnsureDefaultResources(ownerID string) error {
	_, err := r.conn.ExecContext(
		context.Background(),
		`INSERT INTO resources (id, resource_type_id, owner_id)
		 SELECT UUID(), rt.id, ?
		 FROM resource_types rt
		 WHERE rt.owner_id IS NULL
		   AND NOT EXISTS (
		       SELECT 1 FROM resources r
		       WHERE r.owner_id = ? AND r.resource_type_id = rt.id
		   )`,
		ownerID, ownerID,
	)
	return err
}

// GetResourcesByOwnerID retrieves all resources owned by a specific user
func (r *resourceRepository) GetResourcesByOwnerID(ownerID string) ([]*db.Resource, error) {
	rows, err := r.conn.QueryContext(
		context.Background(),
		`SELECT id, resource_type_id, owner_id, created_at FROM resources WHERE owner_id = ?;`,
		ownerID,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var resources []*db.Resource
	for rows.Next() {
		var res db.Resource
		var createdAtStr string
		err := rows.Scan(&res.ID, &res.ResourceTypeID, &res.OwnerID, &createdAtStr)
		if err != nil {
			return nil, err
		}
		// Parse the MySQL timestamp string to time.Time
		res.CreatedAt, err = time.Parse("2006-01-02 15:04:05", createdAtStr)
		if err != nil {
			// Try alternative format with microseconds
			res.CreatedAt, err = time.Parse("2006-01-02 15:04:05.000000", createdAtStr)
			if err != nil {
				return nil, fmt.Errorf("failed to parse created_at: %v", err)
			}
		}
		resources = append(resources, &res)
	}

	if err = rows.Err(); err != nil {
		return nil, err
	}

	return resources, nil
}
