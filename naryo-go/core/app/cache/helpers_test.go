package cache

import (
	"context"
	"fmt"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
)

type testModel struct {
	Id   uuid.UUID
	Name string
}
type testDomainService struct{}

func (ds *testDomainService) Find(id uuid.UUID, name string) (*testModel, error) {
	if name == "error" {
		return nil, fmt.Errorf("test error")
	}
	return &testModel{Id: id, Name: name}, nil
}

func (ds *testDomainService) Delete(id uuid.UUID, name string) error {
	if name == "error" {
		return fmt.Errorf("test error")
	}
	return nil
}

type testDomainServiceCache struct {
	testDomainService
	Cache Cache
}

func (ds *testDomainServiceCache) Find(id uuid.UUID, name string) (*testModel, error) {
	return GetOrSet[*testModel](context.Background(), ds.Cache, func() (*testModel, error) {
		return ds.testDomainService.Find(id, name)
	}, "test_model", id)
}

func (ds *testDomainServiceCache) Delete(id uuid.UUID, name string) error {
	return Evict(context.Background(), ds.Cache, func() error {
		return ds.testDomainService.Delete(id, name)
	}, "test_model", id)
}

type testCache struct {
	Elements map[string]any
}

func newTestCache() *testCache {
	return &testCache{Elements: make(map[string]any)}
}

func (c *testCache) Get(ctx context.Context, key string) (any, error) {
	value, ok := c.Elements[key]
	if !ok {
		return nil, fmt.Errorf("key not found")
	}
	return value, nil
}

func (c *testCache) Set(ctx context.Context, key string, value any) error {
	c.Elements[key] = value
	return nil
}

func (c *testCache) Delete(ctx context.Context, key string) error {
	delete(c.Elements, key)
	return nil
}

func TestCacheHelpers_GetOrSetOk(t *testing.T) {
	cacheDecorator := testDomainServiceCache{Cache: newTestCache()}
	id := uuid.New()
	name := "testName"
	testModel, err := cacheDecorator.Find(id, name)
	assert.Nil(t, err)
	assert.Equal(t, testModel.Id, id)
	assert.Equal(t, testModel.Name, name)

	// Calling the service with same key parameters, should return cached value
	testModel, err = cacheDecorator.Find(id, "testName2")
	assert.Nil(t, err)
	assert.Equal(t, testModel.Id, id)
	assert.Equal(t, testModel.Name, name)
}

func TestCacheHelpers_GetOrSetError(t *testing.T) {
	cacheDecorator := testDomainServiceCache{Cache: newTestCache()}
	testModel, err := cacheDecorator.Find(uuid.New(), "error")
	assert.NotNil(t, err)
	assert.Nil(t, testModel)
}

func TestCacheHelpers_EvictOk(t *testing.T) {
	cacheDecorator := testDomainServiceCache{Cache: newTestCache()}
	id := uuid.New()
	name := "testName"
	testModel, err := cacheDecorator.Find(id, name)
	assert.Nil(t, err)
	assert.Equal(t, testModel.Id, id)
	assert.Equal(t, testModel.Name, name)

	err = cacheDecorator.Delete(id, name)
	assert.Nil(t, err)

	// After cache evict, no element from cache is returned
	name2 := "testName2"
	testModel, err = cacheDecorator.Find(id, name2)
	assert.Nil(t, err)
	assert.Equal(t, testModel.Id, id)
	assert.Equal(t, testModel.Name, name2)
}

func TestCacheHelpers_EvictError(t *testing.T) {
	cacheDecorator := testDomainServiceCache{Cache: newTestCache()}
	err := cacheDecorator.Delete(uuid.New(), "error")
	assert.NotNil(t, err)
}
