/*
 * LRUCache11 - a templated C++11 based LRU cache class that allows
 * specification of
 * key, value and optionally the map container type (defaults to
 * std::unordered_map)
 * By using the std::unordered_map and a linked list of keys it allows O(1) insert, delete
 * and
 * refresh operations.
 *
 * Adapted from https://github.com/mohaps/lrucache11 (Copyright 2012-22 SAURAV MOHAPATRA)
 */
#include <algorithm>
#include <cstdint>
#include <iostream>
#include <list>
#include <mutex>
#include <stdexcept>
#include <string>
#include <unordered_map>
#include <vector>

namespace lru11 {
/*
 * a noop lockable concept that can be used in place of std::mutex
 */
class NullLock {
 public:
  void lock() {}
  void unlock() {}
  bool try_lock() { return true; }
};

/**
 * error raised when a key not in cache is passed to get()
 */
class KeyNotFound : public std::invalid_argument {
 public:
  KeyNotFound() : std::invalid_argument("key_not_found") {}
};

template <typename K, typename V>
struct KeyValuePair {
 public:
  K key;
  V value;

  KeyValuePair(K k, V v) : key(std::move(k)), value(std::move(v)) {}
};

/**
 *	The LRU Cache class templated by
 *		Key - key type
 *		Value - value type
 *		MapType - an associative container like std::unordered_map
 *		LockType - a lock type derived from the Lock class (default:
 *NullLock = no synchronization)
 *
 *	The default NullLock based template is not thread-safe, however passing
 *Lock=std::mutex will make it
 *	thread-safe
 */
template <class Key, class Value, class Lock = NullLock,
          class Map = std::unordered_map<
              Key, typename std::list<KeyValuePair<Key, Value>>::iterator>>
class Cache {
 public:
  typedef KeyValuePair<Key, Value> node_type;
  typedef std::list<KeyValuePair<Key, Value>> list_type;
  typedef Map map_type;
  typedef Lock lock_type;
  using Guard = std::lock_guard<lock_type>;
  /**
   * the maxSize is the soft limit of keys and (maxSize + elasticity) is the
   * hard limit
   * the cache is allowed to grow till (maxSize + elasticity) and is pruned back
   * to maxSize keys
   * set maxSize = 0 for an unbounded cache (but in that case, you're better off
   * using a std::unordered_map
   * directly anyway! :)
   */
  explicit Cache(size_t maxSize = 64, size_t elasticity = 0)
      : maxSize_(maxSize), elasticity_(elasticity), prunedCount_(0) {}
  virtual ~Cache() = default;
  size_t size() const {
    Guard g(lock_);
    return cache_.size();
  }
  bool empty() const {
    Guard g(lock_);
    return cache_.empty();
  }
  void clear() {
    Guard g(lock_);
    cache_.clear();
    keys_.clear();
  }
  size_t insert(const Key& k, Value v) {
    Guard g(lock_);
    const auto iter = cache_.find(k);
    if (iter != cache_.end()) {
      iter->second->value = v;
      keys_.splice(keys_.begin(), keys_, iter->second);
      return 0;
    }

    keys_.emplace_front(k, std::move(v));
    cache_[k] = keys_.begin();
    return prune();
  }
  /**
    for backward compatibity. redirects to tryGetCopy()
   */
  bool tryGet(const Key& kIn, Value& vOut) {
    return tryGetCopy(kIn, vOut);
  }

  bool tryGetCopy(const Key& kIn, Value& vOut) {
    Guard g(lock_);
    Value tmp;
    if (!tryGetRef_nolock(kIn, tmp)) { return false; }
    vOut = tmp;
    return true;
  }

  bool tryGetRef(const Key& kIn, Value& vOut) {
    Guard g(lock_);
    return tryGetRef_nolock(kIn, vOut);
  }

  bool peekCopy(const Key& kIn, Value& vOut) const {
    Guard g(lock_);
    const auto iter = cache_.find(kIn);
    if (iter == cache_.end()) {
      return false;
    }
    vOut = iter->second->value;
    return true;
  }

  bool remove(const Key& k) {
    Guard g(lock_);
    auto iter = cache_.find(k);
    if (iter == cache_.end()) {
      return false;
    }
    keys_.erase(iter->second);
    cache_.erase(iter);
    return true;
  }
  bool contains(const Key& k) const {
    Guard g(lock_);
    return cache_.find(k) != cache_.end();
  }

  size_t getMaxSize() const { return maxSize_; }
  size_t getElasticity() const { return elasticity_; }
  size_t getPrunedCount() const { return prunedCount_; }
  template <typename F>
  void cwalk(F& f) const {
    Guard g(lock_);
    std::for_each(keys_.begin(), keys_.end(), f);
  }

 protected:
  bool tryGetRef_nolock(const Key& kIn, Value& vOut) {
    const auto iter = cache_.find(kIn);
    if (iter == cache_.end()) {
      return false;
    }
    keys_.splice(keys_.begin(), keys_, iter->second);
    vOut = iter->second->value;
    return true;
  }
  size_t prune() {
    size_t maxAllowed = maxSize_ + elasticity_;
    if (maxSize_ == 0 || cache_.size() <= maxAllowed) {
      return 0;
    }
    size_t count = 0;
    while (cache_.size() > maxSize_) {
      cache_.erase(keys_.back().key);
      keys_.pop_back();
      ++count;
    }
    prunedCount_ += count;
    return count;
  }

 private:
  // Disallow copying.
  Cache(const Cache&) = delete;
  Cache& operator=(const Cache&) = delete;

  mutable Lock lock_;
  Map cache_;
  list_type keys_;
  size_t maxSize_;
  size_t elasticity_;
  size_t prunedCount_;
};

}  // namespace lru11

struct TimedVal {
  std::string data;
  long long exp;
};

static bool is_exp(const TimedVal& tv, long long ts) {
  return tv.exp != -1 && ts >= tv.exp;
}

static void purge_expired(lru11::Cache<std::string, TimedVal>& c, long long ts) {
  std::vector<std::string> dead;
  auto collector = [&](const lru11::KeyValuePair<std::string, TimedVal>& kv) {
    if (is_exp(kv.value, ts)) dead.push_back(kv.key);
  };
  c.cwalk(collector);
  for (const auto& k : dead) c.remove(k);
}

int main() {
  size_t cap;
  int q;
  if (!(std::cin >> cap >> q)) return 0;

  lru11::Cache<std::string, TimedVal> cache(cap, 0);
  long long hits = 0, misses = 0;

  while (q--) {
    std::string cmd;
    long long ts;
    std::cin >> cmd >> ts;
    if (cmd == "PUT") {
      std::string k, v;
      long long ttl;
      std::cin >> k >> v >> ttl;
      long long exp = (ttl == 0) ? -1 : ts + ttl;
      TimedVal cur;
      if (cache.peekCopy(k, cur)) {
        if (is_exp(cur, ts)) {
          cache.remove(k);
        } else {
          cache.insert(k, TimedVal{v, exp});
          continue;
        }
      }
      if (cache.size() >= cap) purge_expired(cache, ts);
      cache.insert(k, TimedVal{v, exp});
    } else if (cmd == "GET") {
      std::string k;
      std::cin >> k;
      TimedVal cur;
      if (!cache.peekCopy(k, cur)) {
        misses++;
        std::cout << "NULL\n";
      } else if (is_exp(cur, ts)) {
        cache.remove(k);
        misses++;
        std::cout << "NULL\n";
      } else {
        cache.tryGet(k, cur);
        hits++;
        std::cout << cur.data << "\n";
      }
    } else if (cmd == "DEL") {
      std::string k;
      std::cin >> k;
      TimedVal cur;
      if (!cache.peekCopy(k, cur)) {
        std::cout << "0\n";
      } else if (is_exp(cur, ts)) {
        cache.remove(k);
        std::cout << "0\n";
      } else {
        cache.remove(k);
        std::cout << "1\n";
      }
    } else if (cmd == "TTL") {
      std::string k;
      std::cin >> k;
      TimedVal cur;
      if (!cache.peekCopy(k, cur)) {
        std::cout << "-2\n";
      } else if (is_exp(cur, ts)) {
        cache.remove(k);
        std::cout << "-2\n";
      } else {
        std::cout << (cur.exp == -1 ? -1 : cur.exp - ts) << "\n";
      }
    } else if (cmd == "TOUCH") {
      std::string k;
      std::cin >> k;
      TimedVal cur;
      if (!cache.peekCopy(k, cur)) {
        std::cout << "0\n";
      } else if (is_exp(cur, ts)) {
        cache.remove(k);
        std::cout << "0\n";
      } else {
        cache.tryGet(k, cur);
        std::cout << "1\n";
      }
    } else if (cmd == "STATS") {
      purge_expired(cache, ts);
      std::cout << cache.size() << " " << hits << " " << misses << " "
                << cache.getPrunedCount() << "\n";
    } else if (cmd == "DUMP") {
      purge_expired(cache, ts);
      if (cache.empty()) {
        std::cout << "EMPTY\n";
      } else {
        bool first = true;
        auto printer = [&](const lru11::KeyValuePair<std::string, TimedVal>& kv) {
          if (!first) std::cout << " ";
          std::cout << kv.key;
          first = false;
        };
        cache.cwalk(printer);
        std::cout << "\n";
      }
    }
  }
  return 0;
}
