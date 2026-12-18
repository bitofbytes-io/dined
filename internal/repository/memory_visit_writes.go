package repository

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/bitofbytes-io/dined/internal/model"
	"github.com/google/uuid"
)

func (m *MemoryStore) CreateVisit(ctx context.Context, input model.VisitInput) (*uuid.UUID, error) {
	input, photos, err := prepareVisitInput(ctx, input)
	if err != nil {
		return nil, err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if err := ctx.Err(); err != nil {
		return nil, err
	}

	picker, ratings, tags, err := m.visitReferences(input)
	if err != nil {
		return nil, err
	}
	restaurant, err := m.resolveRestaurant(input)
	if err != nil {
		return nil, err
	}

	visit := model.Visit{
		ID:         uuid.New(),
		Restaurant: restaurant,
		VisitedAt:  input.VisitedAt,
		Picker:     picker,
		PriceLevel: input.PriceLevel,
		Notes:      nullableString(input.Notes),
		CreatedAt:  time.Now(),
		UpdatedAt:  time.Now(),
	}
	visit.Ratings = ratings
	visit.Photos = photosFromPrepared(visit.ID, photos, 0)
	visit.Tags = m.withNewTag(tags, input.NewTag)
	m.visits = append(m.visits, visit)
	m.markWantToTryDone(restaurant.ID)
	return &visit.ID, nil
}

func (m *MemoryStore) UpdateVisit(ctx context.Context, id uuid.UUID, input model.VisitInput) error {
	input, preparedPhotos, err := prepareVisitInput(ctx, input)
	if err != nil {
		return err
	}
	if input.RestaurantID == nil {
		return errors.New("restaurant is required")
	}

	m.mu.Lock()
	defer m.mu.Unlock()
	if err := ctx.Err(); err != nil {
		return err
	}

	restaurant, ok := m.findRestaurant(input.RestaurantID)
	if !ok {
		return errors.New("restaurant not found")
	}
	picker, ratings, tags, err := m.visitReferences(input)
	if err != nil {
		return err
	}
	visitIndex := -1
	for i := range m.visits {
		if m.visits[i].ID == id {
			visitIndex = i
			break
		}
	}
	if visitIndex == -1 {
		return errors.New("visit not found")
	}

	photos, err := m.reconciledVisitPhotos(m.visits[visitIndex], input, preparedPhotos)
	if err != nil {
		return err
	}

	// Like Postgres, only a dine moved to another restaurant clears that one's item.
	if m.visits[visitIndex].Restaurant.ID != restaurant.ID {
		m.markWantToTryDone(restaurant.ID)
	}
	m.visits[visitIndex].Restaurant = restaurant
	m.visits[visitIndex].VisitedAt = input.VisitedAt
	m.visits[visitIndex].Picker = picker
	m.visits[visitIndex].PriceLevel = input.PriceLevel
	m.visits[visitIndex].Notes = nullableString(input.Notes)
	m.visits[visitIndex].Ratings = ratings
	m.visits[visitIndex].Tags = m.withNewTag(tags, input.NewTag)
	m.visits[visitIndex].Photos = photos
	m.visits[visitIndex].UpdatedAt = time.Now()
	return nil
}

func (m *MemoryStore) personByID(id uuid.UUID) model.Person {
	for _, person := range m.people {
		if person.ID == id {
			return person
		}
	}
	return model.Person{}
}

// pickerFromInput returns the picker a visit input names: nil for Everybody,
// or model.ErrUnknownPicker when the ID is not one of the people.
func (m *MemoryStore) pickerFromInput(id *uuid.UUID) (*model.Person, error) {
	if id == nil {
		return nil, nil
	}
	for _, person := range m.people {
		if person.ID == *id {
			picker := person
			return &picker, nil
		}
	}
	return nil, model.ErrUnknownPicker
}

// Resolve all references before changing the restaurant, tags or visit.
// Callers hold the write lock through the rest of the save.
func (m *MemoryStore) visitReferences(in model.VisitInput) (*model.Person, []model.Rating, []model.Tag, error) {
	picker, err := m.pickerFromInput(in.PickerID)
	if err != nil {
		return nil, nil, nil, err
	}
	var ratings []model.Rating
	for _, person := range m.people {
		if score, ok := in.Ratings[person.ID]; ok {
			ratings = append(ratings, model.Rating{Person: person, Score: score})
		}
	}
	if len(ratings) != len(in.Ratings) {
		return nil, nil, nil, errors.New("unknown rater")
	}
	wanted := make(map[uuid.UUID]bool, len(in.TagIDs))
	for _, id := range in.TagIDs {
		wanted[id] = true
	}
	var tags []model.Tag
	for _, tag := range m.tags {
		if wanted[tag.ID] {
			tags = append(tags, tag)
		}
	}
	if len(tags) != len(wanted) {
		return nil, nil, nil, errors.New("unknown tag")
	}
	return picker, ratings, tags, nil
}

func (m *MemoryStore) withNewTag(tags []model.Tag, raw string) []model.Tag {
	name := strings.TrimSpace(raw)
	if name == "" {
		return tags
	}
	for _, tag := range tags {
		if tag.Name == name {
			return tags
		}
	}
	for _, tag := range m.tags {
		if tag.Name == name {
			return append(tags, tag)
		}
	}
	tag := model.Tag{ID: uuid.New(), Name: name}
	m.tags = append(m.tags, tag)
	return append(tags, tag)
}
