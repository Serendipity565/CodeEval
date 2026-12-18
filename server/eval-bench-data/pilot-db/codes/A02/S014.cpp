#include <cstdint>
#include <iostream>
#include <list>
#include <optional>
#include <string>
#include <unordered_map>
#include <vector>

namespace cache {

constexpr std::int64_t kNeverExpire = -1;

struct StatsSnapshot {
    std::size_t activeCount = 0;
    std::int64_t hits = 0;
    std::int64_t misses = 0;
    std::int64_t evicted = 0;
};

/// @brief LRU cache with per-entry TTL expiration and deterministic eviction order.
class ExpiringLruCache {
public:
    explicit ExpiringLruCache(std::size_t capacity) : capacity_(capacity) {}

    void put(std::int64_t timestamp, const std::string& key, const std::string& value, std::int64_t ttl) {
        const std::int64_t expireAt = (ttl == 0) ? kNeverExpire : (timestamp + ttl);

        if (auto it = lookup_.find(key); it != lookup_.end()) {
            if (isExpired(*it->second, timestamp)) {
                removeByIterator(it);
            } else {
                it->second->value = value;
                it->second->expireAt = expireAt;
                promote(it->second);
                return;
            }
        }

        if (entries_.size() >= capacity_) {
            purgeExpired(timestamp);
        }
        if (entries_.size() >= capacity_) {
            evictLeastRecentlyUsed();
        }

        entries_.push_front(Record{key, value, expireAt});
        lookup_.emplace(key, entries_.begin());
    }

    [[nodiscard]] std::optional<std::string> get(std::int64_t timestamp, const std::string& key) {
        auto it = findActive(timestamp, key);
        if (!it.has_value()) {
            ++misses_;
            return std::nullopt;
        }
        ++hits_;
        promote(*it);
        return (*it)->value;
    }

    [[nodiscard]] bool erase(std::int64_t timestamp, const std::string& key) {
        auto mapIt = lookup_.find(key);
        if (mapIt == lookup_.end()) {
            return false;
        }
        if (isExpired(*mapIt->second, timestamp)) {
            removeByIterator(mapIt);
            return false;
        }
        removeByIterator(mapIt);
        return true;
    }

    [[nodiscard]] std::int64_t remainingTtl(std::int64_t timestamp, const std::string& key) {
        auto it = findActive(timestamp, key);
        if (!it.has_value()) {
            return -2;
        }
        const std::int64_t expireAt = (*it)->expireAt;
        return (expireAt == kNeverExpire) ? -1 : (expireAt - timestamp);
    }

    [[nodiscard]] bool touch(std::int64_t timestamp, const std::string& key) {
        auto it = findActive(timestamp, key);
        if (!it.has_value()) {
            return false;
        }
        promote(*it);
        return true;
    }

    [[nodiscard]] StatsSnapshot stats(std::int64_t timestamp) {
        purgeExpired(timestamp);
        return StatsSnapshot{entries_.size(), hits_, misses_, evicted_};
    }

    [[nodiscard]] std::vector<std::string> dumpKeys(std::int64_t timestamp) {
        purgeExpired(timestamp);
        std::vector<std::string> keys;
        keys.reserve(entries_.size());
        for (const auto& record : entries_) {
            keys.push_back(record.key);
        }
        return keys;
    }

private:
    struct Record {
        std::string key;
        std::string value;
        std::int64_t expireAt;
    };

    using RecordList = std::list<Record>;
    using RecordIter = RecordList::iterator;
    using LookupMap = std::unordered_map<std::string, RecordIter>;

    static bool isExpired(const Record& record, std::int64_t timestamp) noexcept {
        return record.expireAt != kNeverExpire && timestamp >= record.expireAt;
    }

    void promote(RecordIter iter) {
        entries_.splice(entries_.begin(), entries_, iter);
    }

    void removeByIterator(LookupMap::iterator mapIt) {
        entries_.erase(mapIt->second);
        lookup_.erase(mapIt);
    }

    std::optional<RecordIter> findActive(std::int64_t timestamp, const std::string& key) {
        auto mapIt = lookup_.find(key);
        if (mapIt == lookup_.end()) {
            return std::nullopt;
        }
        if (isExpired(*mapIt->second, timestamp)) {
            removeByIterator(mapIt);
            return std::nullopt;
        }
        return mapIt->second;
    }

    void purgeExpired(std::int64_t timestamp) {
        for (auto it = entries_.begin(); it != entries_.end();) {
            if (isExpired(*it, timestamp)) {
                lookup_.erase(it->key);
                it = entries_.erase(it);
            } else {
                ++it;
            }
        }
    }

    void evictLeastRecentlyUsed() {
        if (entries_.empty()) {
            return;
        }
        lookup_.erase(entries_.back().key);
        entries_.pop_back();
        ++evicted_;
    }

    std::size_t capacity_;
    std::int64_t hits_ = 0;
    std::int64_t misses_ = 0;
    std::int64_t evicted_ = 0;
    RecordList entries_;
    LookupMap lookup_;
};

} // namespace cache

int main() {
    std::ios::sync_with_stdio(false);
    std::cin.tie(nullptr);

    std::size_t capacity = 0;
    int operationCount = 0;
    if (!(std::cin >> capacity >> operationCount)) {
        return 0;
    }

    cache::ExpiringLruCache store(capacity);
    for (int i = 0; i < operationCount; ++i) {
        std::string op;
        std::int64_t timestamp = 0;
        std::cin >> op >> timestamp;

        if (op == "PUT") {
            std::string key, value;
            std::int64_t ttl = 0;
            std::cin >> key >> value >> ttl;
            store.put(timestamp, key, value, ttl);
        } else if (op == "GET") {
            std::string key;
            std::cin >> key;
            auto result = store.get(timestamp, key);
            std::cout << (result.has_value() ? *result : "NULL") << '\n';
        } else if (op == "DEL") {
            std::string key;
            std::cin >> key;
            std::cout << (store.erase(timestamp, key) ? 1 : 0) << '\n';
        } else if (op == "TTL") {
            std::string key;
            std::cin >> key;
            std::cout << store.remainingTtl(timestamp, key) << '\n';
        } else if (op == "TOUCH") {
            std::string key;
            std::cin >> key;
            std::cout << (store.touch(timestamp, key) ? 1 : 0) << '\n';
        } else if (op == "STATS") {
            const auto snap = store.stats(timestamp);
            std::cout << snap.activeCount << ' ' << snap.hits << ' ' << snap.misses << ' ' << snap.evicted << '\n';
        } else if (op == "DUMP") {
            const auto keys = store.dumpKeys(timestamp);
            if (keys.empty()) {
                std::cout << "EMPTY\n";
            } else {
                for (std::size_t j = 0; j < keys.size(); ++j) {
                    if (j > 0) std::cout << ' ';
                    std::cout << keys[j];
                }
                std::cout << '\n';
            }
        }
    }
    return 0;
}
