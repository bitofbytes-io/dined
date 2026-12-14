package repository

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/bitofbytes-io/dined/internal/apptime"
	"github.com/bitofbytes-io/dined/internal/model"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

const googlePlaceIDIndex = "idx_restaurants_google_place_id"

// Restaurants lists up to 50 saved restaurants by name. A non-empty q keeps the
// ones whose name, address, city, category or a tag on any of their visits
// contains it, ignoring case. The text is matched literally, so % and _ are
// not wildcards.
func (s *Store) Restaurants(ctx context.Context, q string) ([]model.Restaurant, error) {
	query := `
		SELECT id, name, address, city, latitude, longitude, phone, website, google_place_id,
		       google_rating, google_price_level, category, is_chain, closed_at, created_at, updated_at
		FROM restaurants
		WHERE $2 = ''
		   OR name ILIKE '%' || $1 || '%' ESCAPE E'\\'
		   OR coalesce(address, '') ILIKE '%' || $1 || '%' ESCAPE E'\\'
		   OR coalesce(city, '') ILIKE '%' || $1 || '%' ESCAPE E'\\'
		   OR coalesce(category, '') ILIKE '%' || $1 || '%' ESCAPE E'\\'
		   OR EXISTS (
		     SELECT 1
		     FROM dining_visits v
		     JOIN visit_tags vt ON vt.visit_id = v.id
		     JOIN tags t ON t.id = vt.tag_id
		     WHERE v.restaurant_id = restaurants.id
		       AND t.name ILIKE '%' || $1 || '%' ESCAPE E'\\'
		   )
		ORDER BY name
		LIMIT 50`
	q = strings.TrimSpace(q)
	rows, err := s.pool.Query(ctx, query, likeLiteral(q), q)
	if err != nil {
		return nil, fmt.Errorf("list restaurants: %w", err)
	}
	defer rows.Close()

	var restaurants []model.Restaurant
	for rows.Next() {
		restaurant, err := scanRestaurant(rows)
		if err != nil {
			return nil, err
		}
		restaurants = append(restaurants, restaurant)
	}
	return restaurants, rows.Err()
}

func (s *Store) Restaurant(ctx context.Context, id uuid.UUID) (*model.Restaurant, error) {
	row := s.pool.QueryRow(ctx, `
		SELECT id, name, address, city, latitude, longitude, phone, website, google_place_id,
		       google_rating, google_price_level, category, is_chain, closed_at, created_at, updated_at
		FROM restaurants
		WHERE id = $1`, id)
	restaurant, err := scanRestaurant(row)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, nil
		}
		return nil, err
	}
	return &restaurant, nil
}

// RestaurantsByPlaceIDs loads the saved restaurants linked to any of the
// Google place IDs, keyed by place ID. Unknown IDs are left out.
func (s *Store) RestaurantsByPlaceIDs(ctx context.Context, placeIDs []string) (map[string]model.Restaurant, error) {
	restaurants := map[string]model.Restaurant{}
	if len(placeIDs) == 0 {
		return restaurants, nil
	}
	rows, err := s.pool.Query(ctx, `
		SELECT id, name, address, city, latitude, longitude, phone, website, google_place_id,
		       google_rating, google_price_level, category, is_chain, closed_at, created_at, updated_at
		FROM restaurants
		WHERE google_place_id = ANY($1)`, placeIDs)
	if err != nil {
		return nil, fmt.Errorf("restaurants by place ID: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		restaurant, err := scanRestaurant(rows)
		if err != nil {
			return nil, err
		}
		restaurants[*restaurant.GooglePlaceID] = restaurant
	}
	return restaurants, rows.Err()
}

func (s *Store) VisitedRestaurantMapPoints(ctx context.Context) ([]model.RestaurantMapPoint, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT r.id, r.name, r.latitude, r.longitude, COUNT(v.id), MAX(v.visited_at)
		FROM restaurants r
		JOIN dining_visits v ON v.restaurant_id = r.id
		WHERE r.latitude IS NOT NULL
		  AND r.longitude IS NOT NULL
		GROUP BY r.id, r.name, r.latitude, r.longitude
		ORDER BY MAX(v.visited_at) DESC, r.name`)
	if err != nil {
		return nil, fmt.Errorf("visited restaurant map points: %w", err)
	}
	defer rows.Close()

	var points []model.RestaurantMapPoint
	for rows.Next() {
		var point model.RestaurantMapPoint
		if err := rows.Scan(&point.RestaurantID, &point.Name, &point.Latitude, &point.Longitude, &point.VisitCount, &point.LatestVisitedAt); err != nil {
			return nil, fmt.Errorf("scan visited restaurant map point: %w", err)
		}
		points = append(points, point)
	}
	return points, rows.Err()
}

func (s *Store) UpdateRestaurantGoogleMetadata(ctx context.Context, id uuid.UUID, metadata model.GoogleRestaurantMetadata) error {
	latitude, longitude, phone, website, googleRating, googlePriceLevel := googleMetadataValues(metadata)
	category := nullableString(metadata.Category)
	_, err := s.pool.Exec(ctx, `
		UPDATE restaurants
		SET latitude = COALESCE($2, latitude),
		    longitude = COALESCE($3, longitude),
		    phone = COALESCE($4, phone),
		    website = COALESCE($5, website),
		    google_rating = COALESCE($6, google_rating),
		    google_price_level = COALESCE($7, google_price_level),
		    category = COALESCE($8, category),
		    updated_at = NOW()
		WHERE id = $1`, id, latitude, longitude, phone, website, googleRating, googlePriceLevel, category)
	if err != nil {
		return fmt.Errorf("update restaurant google metadata: %w", err)
	}
	return nil
}

func (s *Store) LinkRestaurantGooglePlace(ctx context.Context, id uuid.UUID, link model.GooglePlaceLink) error {
	placeID := strings.TrimSpace(link.PlaceID)
	if placeID == "" {
		return errors.New("link restaurant google place: empty place id")
	}
	latitude, longitude, phone, website, googleRating, googlePriceLevel := googleMetadataValues(link.Metadata)
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		var name string
		var currentPlaceID *string
		// Lock the row so a concurrent link or visit is seen here.
		err := tx.QueryRow(ctx, `SELECT name, google_place_id FROM restaurants WHERE id = $1 FOR UPDATE`, id).Scan(&name, &currentPlaceID)
		if errors.Is(err, pgx.ErrNoRows) {
			return model.ErrRestaurantNotFound
		}
		if err != nil {
			return fmt.Errorf("find restaurant to link: %w", err)
		}
		if currentPlaceID != nil && *currentPlaceID != placeID {
			return &model.PlaceConflictError{Restaurant: name}
		}
		if currentPlaceID == nil {
			var owner string
			err := tx.QueryRow(ctx, `SELECT name FROM restaurants WHERE google_place_id = $1 AND id <> $2`, placeID, id).Scan(&owner)
			if err == nil {
				return &model.PlaceConflictError{Restaurant: name, Owner: owner}
			}
			if !errors.Is(err, pgx.ErrNoRows) {
				return fmt.Errorf("find place id owner: %w", err)
			}
		}
		_, err = tx.Exec(ctx, `
			UPDATE restaurants
			SET google_place_id = $2,
			    name = COALESCE($3, name),
			    address = COALESCE($4, address),
			    city = COALESCE($5, city),
			    latitude = COALESCE($6, latitude),
			    longitude = COALESCE($7, longitude),
			    phone = COALESCE($8, phone),
			    website = COALESCE($9, website),
			    google_rating = COALESCE($10, google_rating),
			    google_price_level = COALESCE($11, google_price_level),
			    category = COALESCE($12, category),
			    updated_at = NOW()
			WHERE id = $1`,
			id, placeID, nullableString(link.Name), nullableString(link.Address), nullableString(link.City),
			latitude, longitude, phone, website, googleRating, googlePriceLevel, nullableString(link.Metadata.Category))
		return err
	})
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) && pgErr.Code == "23505" && pgErr.ConstraintName == googlePlaceIDIndex {
		// Another restaurant took the place between the owner check and the update.
		return s.placeOwnedConflict(ctx, id, placeID)
	}
	if err != nil {
		var conflict *model.PlaceConflictError
		if errors.As(err, &conflict) || errors.Is(err, model.ErrRestaurantNotFound) {
			return err
		}
		return fmt.Errorf("link restaurant google place: %w", err)
	}
	return nil
}

// placeOwnedConflict names the restaurant that owns placeID, after a unique violation on it.
func (s *Store) placeOwnedConflict(ctx context.Context, id uuid.UUID, placeID string) error {
	var name, owner string
	if err := s.pool.QueryRow(ctx, `SELECT name FROM restaurants WHERE id = $1`, id).Scan(&name); err != nil {
		return fmt.Errorf("find restaurant to link: %w", err)
	}
	if err := s.pool.QueryRow(ctx, `SELECT name FROM restaurants WHERE google_place_id = $1 AND id <> $2`, placeID, id).Scan(&owner); err != nil {
		return fmt.Errorf("find place id owner: %w", err)
	}
	return &model.PlaceConflictError{Restaurant: name, Owner: owner}
}

func (s *Store) DeleteRestaurantIfUnvisited(ctx context.Context, id uuid.UUID) (bool, error) {
	tag, err := s.pool.Exec(ctx, `
		DELETE FROM restaurants r
		WHERE r.id = $1
		  AND NOT EXISTS (
		    SELECT 1
		    FROM dining_visits v
		    WHERE v.restaurant_id = r.id
		  )`, id)
	if err != nil {
		return false, err
	}
	return tag.RowsAffected() > 0, nil
}

func (s *Store) UpdateRestaurant(ctx context.Context, id uuid.UUID, input model.RestaurantInput) error {
	if err := input.Validate(); err != nil {
		return err
	}

	result, err := s.pool.Exec(ctx, `
		UPDATE restaurants
		SET name = $2,
		    address = $3,
		    city = $4,
		    phone = $5,
		    website = $6,
		    google_rating = $7,
		    google_price_level = $8,
		    category = $9,
		    is_chain = $10,
		    closed_at = CASE WHEN $11 THEN COALESCE(closed_at, $12::date) ELSE NULL END
		WHERE id = $1`,
		id,
		strings.TrimSpace(input.Name),
		nullableString(input.Address),
		nullableString(input.City),
		nullableString(input.Phone),
		nullableString(input.Website),
		input.GoogleRating,
		input.GooglePriceLevel,
		nullableString(input.Category),
		input.IsChain,
		input.Closed,
		closingDate(time.Now()),
	)
	if err != nil {
		return fmt.Errorf("update restaurant: %w", err)
	}
	if result.RowsAffected() == 0 {
		return pgx.ErrNoRows
	}
	return nil
}

func (s *Store) ToggleChain(ctx context.Context, id uuid.UUID, isChain bool) error {
	_, err := s.pool.Exec(ctx, `UPDATE restaurants SET is_chain = $2 WHERE id = $1`, id, isChain)
	return err
}

// closingDate is the calendar date, in the app's Eastern time, a restaurant is
// marked closed on, as midnight UTC the way a DATE column reads back.
func closingDate(now time.Time) time.Time {
	year, month, day := now.In(apptime.EasternLocation()).Date()
	return time.Date(year, month, day, 0, 0, 0, 0, time.UTC)
}

type restaurantScanner interface {
	Scan(dest ...any) error
}

func scanRestaurant(row restaurantScanner) (model.Restaurant, error) {
	var restaurant model.Restaurant
	err := row.Scan(
		&restaurant.ID,
		&restaurant.Name,
		&restaurant.Address,
		&restaurant.City,
		&restaurant.Latitude,
		&restaurant.Longitude,
		&restaurant.Phone,
		&restaurant.Website,
		&restaurant.GooglePlaceID,
		&restaurant.GoogleRating,
		&restaurant.GooglePriceLevel,
		&restaurant.Category,
		&restaurant.IsChain,
		&restaurant.ClosedAt,
		&restaurant.CreatedAt,
		&restaurant.UpdatedAt,
	)
	if err != nil {
		return model.Restaurant{}, fmt.Errorf("scan restaurant: %w", err)
	}
	return restaurant, nil
}

func googleMetadataValues(metadata model.GoogleRestaurantMetadata) (*float64, *float64, *string, *string, *float64, *int) {
	return metadata.Latitude,
		metadata.Longitude,
		nullableString(metadata.Phone),
		nullableString(metadata.Website),
		metadata.GoogleRating,
		metadata.GooglePriceLevel
}

// likeLiteral escapes the LIKE metacharacters in s so ILIKE matches it as plain text.
func likeLiteral(s string) string {
	return strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`).Replace(s)
}
