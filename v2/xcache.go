package xcore

import (
	"container/list"
	"sync"
	"time"
)

// XCacheEntry is the cache basic structure to save some data in memory.
type XCacheEntry struct {
	// The cache entry has a time to measure expiration if needed, or time of entry in cache:
	// - ctime is the creation time (used to validate the object against its source). Never modified after creation.
	ctime time.Time
	// - rtime is the last read time (used to clean the cache: the less accessed objects are removed).
	rtime time.Time
	// - ttl is the max duration of object in cache (ctime + ttl > now = invalid). Can be modified by SetTTL: always read/write it under the cache mutex.
	ttl time.Duration
	// The data as itself is an interface to whatever the user need to cache. Never modified after creation (Set always creates a new entry).
	data interface{}
	// elem is the position of the entry key into the pile (ordered by last read time).
	elem *list.Element
}

// XCache is the main cache structure, that contains a collection of XCacheEntries and some metadata.
type XCache struct {
	// "ID": XCache has a unique id (informative).
	ID string
	// "Maxitems": The user can creates a cache with a maximum number of elements into it. In this case, when the cache reaches the maximum number of elements stored, then the system makes a clean of 10% of the oldest elements. This type of use is not recommended since is it heavy in CPU use to clean the cache.
	Maxitems int
	// "Validator" is a function that can be set to check the validity of the data (for instance if the data originates from a file or a database). The validator is called for each Get (and can be heavy for CPU or can wait a long time, for instance if the check is an external database on another cluster). Beware of this.
	Validator func(string, time.Time) bool
	// "Expire": The user can also create an expiration duration, so every elements in the cache is invalidated after a certain amount of time. It is more recommended to use the cache with an expiration duration. The obsolete objects are destroyed when the user tries to use them and return a "non existence" on Get. (this does not use CPU or extra locks).
	Expire time.Duration
	// Not available from outside for security, access of data is based on a mutex
	// "mutex": The cache owns a mutex to lock access to data to read/write/delete/clean the data, to allow concurrency and multithreading of the cache.
	mutex sync.RWMutex
	// "items": The items are a map to cache entries, accessed by the key of entries.
	items map[string]*XCacheEntry
	// "pile": The pile keeps the object keys ordered by date of reading (oldest first), so it's fast to clean the data.
	// It is a doubly linked list: move, remove and clean of an entry are O(1).
	pile *list.List
}

// NewXCache function will create a new XCache structure.
// The XCache is resident in memory, supports multithreading and concurrency.
// "id" is the unique id of the XCache.
// "maxitems" is the max authorized quantity of objects into the XCache. If 0, the cache hast no limit in quantity of objects.
// "expire" is a max duration of the objects into the cache. If 0, no limit
// Returns the *XCache created.
func NewXCache(id string, maxitems int, expire time.Duration) *XCache {
	return &XCache{
		ID:        id,
		Maxitems:  maxitems,
		Validator: nil,
		Expire:    expire,
		items:     make(map[string]*XCacheEntry),
		pile:      list.New(),
	}
}

// mInit initializes the internal structures if the XCache has been created without NewXCache.
// No lock into this func since it has been set by entry func already.
func (c *XCache) mInit() {
	if c.items == nil {
		c.items = make(map[string]*XCacheEntry)
	}
	if c.pile == nil {
		c.pile = list.New()
	}
}

// isExpired returns true if an entry created at ctime, with its own ttl, is expired at now,
// either by its own TTL or by the cache Expire duration.
func (c *XCache) isExpired(ctime time.Time, ttl time.Duration, now time.Time) bool {
	if ttl != 0 && ctime.Add(ttl).Before(now) {
		return true
	}
	if c.Expire != 0 && ctime.Add(c.Expire).Before(now) {
		return true
	}
	return false
}

// Set will set an entry in the cache.
// If the entry already exists, just replace it with a new creation date.
// If the entry does not exist, it will insert it in the cache and if the cache if full (maxitems reached), then a clean is called to remove 10%.
// Returns nothing.
func (c *XCache) Set(key string, indata interface{}) {
	c.mutex.Lock()
	defer c.mutex.Unlock()
	c.mInit()
	// if the entry already exists, remove its old position from the pile
	if old, ok := c.items[key]; ok {
		c.pile.Remove(old.elem)
	}
	now := time.Now()
	x := &XCacheEntry{ctime: now, rtime: now, data: indata}
	x.elem = c.pile.PushBack(key)
	c.items[key] = x
	if c.Maxitems > 0 && len(c.items) > c.Maxitems {
		// We need a cleaning
		c.mClean(10)
	}
}

// SetTTL will set a TTL on the entry in the cache.
// If the entry exists, just ads the TTL to the entry
// If the entry does not exist, it does nothing
// Returns nothing.
func (c *XCache) SetTTL(key string, duration time.Duration) {
	c.mutex.Lock()
	defer c.mutex.Unlock()
	if x, ok := c.items[key]; ok {
		x.ttl = duration
	}
}

// Get will get the value of an entry.
// If the entry does not exists, returns nil, false.
// If the entry exists and is invalidated by time or validator function, then returns nil, true.
// If the entry is good, return <value>, false.
func (c *XCache) Get(key string) (interface{}, bool) {
	// Read everything needed from the entry under the read lock: ttl can be modified concurrently by SetTTL.
	c.mutex.RLock()
	x, ok := c.items[key]
	if !ok {
		c.mutex.RUnlock()
		return nil, false
	}
	ctime, ttl, data := x.ctime, x.ttl, x.data
	c.mutex.RUnlock()

	// expired by TTL or by cache Expire ?
	now := time.Now()
	if c.isExpired(ctime, ttl, now) {
		c.delIfSame(key, x)
		return nil, true
	}
	// The validator is called without any lock held: it can be slow.
	if c.Validator != nil {
		if b := c.Validator(key, ctime); !b {
			c.delIfSame(key, x)
			return nil, true
		}
	}

	// Refresh the read position, only if the entry is still the one we read:
	// another goroutine may have deleted or replaced it in the meantime.
	c.mutex.Lock()
	if cur, ok := c.items[key]; ok && cur == x {
		x.rtime = now
		c.pile.MoveToBack(x.elem)
	}
	c.mutex.Unlock()
	return data, false
}

// delIfSame will delete the entry of the cache only if it is still the same entry x.
// It is used when an entry read without the lock is found invalid: if another goroutine
// has replaced it meanwhile with a Set, the new (valid) entry must not be deleted.
// Returns true if the entry has been deleted.
func (c *XCache) delIfSame(key string, x *XCacheEntry) bool {
	c.mutex.Lock()
	defer c.mutex.Unlock()
	if cur, ok := c.items[key]; ok && cur == x {
		delete(c.items, key)
		c.pile.Remove(x.elem)
		return true
	}
	return false
}

// Del will delete the entry of the cache if it exists.
func (c *XCache) Del(key string) {
	c.mutex.Lock()
	defer c.mutex.Unlock()
	if x, ok := c.items[key]; ok {
		delete(c.items, key)
		c.pile.Remove(x.elem)
	}
}

// Count will return the quantity of entries in the cache.
func (c *XCache) Count() int {
	c.mutex.RLock()
	defer c.mutex.RUnlock()
	return len(c.items)
}

// mClean will delete expired entries and free items until perc% of the current
// cache size has been removed in total. It does not set locks; the caller must do it.
// perc = 0 to 100 (percentage to clean).
// Expired entries (by the cache Expire duration or by their own TTL) are removed first
// and count toward the perc% target: only the remaining difference (target - expired)
// is taken from the oldest read entries. If expiration alone already reaches the target,
// no extra (valid) entry is removed.
// Returns the total quantity of removed entries (expired + oldest).
// It Will **not** verify the cache against its source (if Validator is set). If you want to scan that, use the Verify function.
func (c *XCache) mClean(perc int) int {
	c.mInit()
	now := time.Now()
	// target is the total amount to remove, as perc% of the current cache size.
	// Expired entries removed below count toward this same target (they are not
	// an extra, independent removal).
	target := len(c.items) * perc / 100

	removed := 0
	// 1. clean all expired items first; they count toward the target
	// (deleting from a map while ranging over it is safe in Go)
	for k, x := range c.items {
		if c.isExpired(x.ctime, x.ttl, now) {
			delete(c.items, k)
			c.pile.Remove(x.elem)
			removed++
		}
	}

	// 2. only remove what is still missing to reach the target, oldest read first.
	for num := target - removed; num > 0; num-- {
		front := c.pile.Front()
		if front == nil {
			break
		}
		c.pile.Remove(front)
		delete(c.items, front.Value.(string))
		removed++
	}
	return removed
}

// Clean will delete expired entries, and free perc% of max items based on time.
// perc = 0 to 100 (percentage to clean).
// Returns quantity of removed entries.
// It Will **not** verify the cache against its source (if Validator is set). If you want to scan that, use the Verify function.
func (c *XCache) Clean(perc int) int {
	c.mutex.Lock()
	defer c.mutex.Unlock()
	return c.mClean(perc)
}

// Verify will first, Clean(0) keeping all the entries, then will delete expired entries using the Validator function.
// Returns the quantity of removed entries.
// Based on what the validator function does, calling Verify can be **very** slow and cpu dependant. Be very careful.
func (c *XCache) Verify() int {
	// 1. clean all expired items, do not touch others
	i := c.Clean(0)
	// 2. If there is a validator, verifies anything
	// Take a snapshot of the cache to avoid to lock it during the whole process, since the validator can be very long and cpu intensive. We will just lock it to delete the invalid entries.
	if c.Validator != nil {
		c.mutex.RLock()
		snapshot := make(map[string]*XCacheEntry, len(c.items))
		for k, v := range c.items {
			snapshot[k] = v
		}
		c.mutex.RUnlock()
		for k, x := range snapshot {
			// ctime is never modified after creation: safe to read without lock
			if b := c.Validator(k, x.ctime); !b {
				// only delete the entry we validated, not a new one Set meanwhile
				if c.delIfSame(k, x) {
					i++
				}
			}
		}
	}
	return i
}

// Flush will empty the whole cache and free all the memory of it.
// Returns nothing.
func (c *XCache) Flush() {
	c.mutex.Lock()
	defer c.mutex.Unlock()
	c.items = make(map[string]*XCacheEntry)
	c.pile = list.New()
}
