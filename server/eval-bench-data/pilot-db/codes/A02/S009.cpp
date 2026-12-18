#include <iostream>
#include <list>
#include <string>
#include <unordered_map>

// 缓存条目结构：保存键、值以及过期时间戳（-1 表示永不过期）
struct CacheEntry {
    std::string key;
    std::string value;
    long long expireAt;
};

/**
 * 支持 TTL 过期机制与容量淘汰的 LRU 缓存实现
 * 使用 std::list 维护访问顺序（头部为最近使用，尾部为最久未使用），
 * 配合 std::unordered_map 实现 O(1) 定位。
 */
class TTLLRUCache {
public:
    explicit TTLLRUCache(std::size_t capacity)
        : capacity_(capacity), hits_(0), misses_(0), evicted_(0) {}

    // 插入或更新键值对
    void put(long long ts, const std::string& key, const std::string& value, long long ttl) {
        long long expireAt = (ttl == 0) ? -1 : (ts + ttl);

        auto it = index_.find(key);
        if (it != index_.end()) {
            // 若原键已过期，先将其移除，按新键插入逻辑处理
            if (isExpired(*it->second, ts)) {
                eraseEntry(it);
            } else {
                // 更新已有未过期键的值和过期时间，并移动到链表头部
                it->second->value = value;
                it->second->expireAt = expireAt;
                moveToFront(it->second);
                return;
            }
        }

        // 容量已满时，优先清理当前时刻所有已过期的条目
        if (order_.size() >= capacity_) {
            purgeExpired(ts);
        }

        // 清理后仍满容量，则淘汰链表尾部（最久未使用）的未过期条目
        if (order_.size() >= capacity_) {
            const std::string& victimKey = order_.back().key;
            index_.erase(victimKey);
            order_.pop_back();
            ++evicted_;
        }

        // 插入到链表头部并建立索引
        order_.push_front(CacheEntry{key, value, expireAt});
        index_[key] = order_.begin();
    }

    // 查询键对应的值，命中则刷新访问顺序
    std::string get(long long ts, const std::string& key) {
        auto it = index_.find(key);
        if (it == index_.end()) {
            ++misses_;
            return "NULL";
        }
        if (isExpired(*it->second, ts)) {
            eraseEntry(it);
            ++misses_;
            return "NULL";
        }
        ++hits_;
        moveToFront(it->second);
        return it->second->value;
    }

    // 删除指定键，返回是否成功删除有效键
    int del(long long ts, const std::string& key) {
        auto it = index_.find(key);
        if (it == index_.end()) {
            return 0;
        }
        if (isExpired(*it->second, ts)) {
            eraseEntry(it);
            return 0;
        }
        eraseEntry(it);
        return 1;
    }

    // 查询剩余生存时间：永不过期返回 -1，不存在或已过期返回 -2
    long long ttl(long long ts, const std::string& key) {
        auto it = index_.find(key);
        if (it == index_.end()) {
            return -2;
        }
        if (isExpired(*it->second, ts)) {
            eraseEntry(it);
            return -2;
        }
        if (it->second->expireAt == -1) {
            return -1;
        }
        return it->second->expireAt - ts;
    }

    // 仅刷新键的最近使用位置，不改变过期时间与命中统计
    int touch(long long ts, const std::string& key) {
        auto it = index_.find(key);
        if (it == index_.end()) {
            return 0;
        }
        if (isExpired(*it->second, ts)) {
            eraseEntry(it);
            return 0;
        }
        moveToFront(it->second);
        return 1;
    }

    // 输出统计信息：当前有效键数、命中次数、未命中次数、容量淘汰次数
    void stats(long long ts) {
        purgeExpired(ts);
        std::cout << order_.size() << ' ' << hits_ << ' ' << misses_ << ' ' << evicted_ << '\n';
    }

    // 按从最近使用到最久未使用的顺序输出所有有效键
    void dump(long long ts) {
        purgeExpired(ts);
        if (order_.empty()) {
            std::cout << "EMPTY\n";
            return;
        }
        bool first = true;
        for (const auto& entry : order_) {
            if (!first) {
                std::cout << ' ';
            }
            std::cout << entry.key;
            first = false;
        }
        std::cout << '\n';
    }

private:
    using ListIter = std::list<CacheEntry>::iterator;

    static bool isExpired(const CacheEntry& entry, long long ts) {
        return entry.expireAt != -1 && ts >= entry.expireAt;
    }

    void moveToFront(ListIter it) {
        order_.splice(order_.begin(), order_, it);
    }

    void eraseEntry(std::unordered_map<std::string, ListIter>::iterator mapIt) {
        order_.erase(mapIt->second);
        index_.erase(mapIt);
    }

    void purgeExpired(long long ts) {
        for (auto it = order_.begin(); it != order_.end();) {
            if (isExpired(*it, ts)) {
                index_.erase(it->key);
                it = order_.erase(it);
            } else {
                ++it;
            }
        }
    }

    std::size_t capacity_;
    long long hits_;
    long long misses_;
    long long evicted_;
    std::list<CacheEntry> order_;
    std::unordered_map<std::string, ListIter> index_;
};

int main() {
    std::ios::sync_with_stdio(false);
    std::cin.tie(nullptr);

    std::size_t capacity = 0;
    int queryCount = 0;
    if (!(std::cin >> capacity >> queryCount)) {
        return 0;
    }

    TTLLRUCache cache(capacity);
    std::string command;
    for (int i = 0; i < queryCount; ++i) {
        long long ts = 0;
        std::cin >> command >> ts;
        if (command == "PUT") {
            std::string key, value;
            long long ttl = 0;
            std::cin >> key >> value >> ttl;
            cache.put(ts, key, value, ttl);
        } else if (command == "GET") {
            std::string key;
            std::cin >> key;
            std::cout << cache.get(ts, key) << '\n';
        } else if (command == "DEL") {
            std::string key;
            std::cin >> key;
            std::cout << cache.del(ts, key) << '\n';
        } else if (command == "TTL") {
            std::string key;
            std::cin >> key;
            std::cout << cache.ttl(ts, key) << '\n';
        } else if (command == "TOUCH") {
            std::string key;
            std::cin >> key;
            std::cout << cache.touch(ts, key) << '\n';
        } else if (command == "STATS") {
            cache.stats(ts);
        } else if (command == "DUMP") {
            cache.dump(ts);
        }
    }
    return 0;
}
