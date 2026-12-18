#include <iostream>
#include <list>
#include <string>
#include <unordered_map>

using namespace std;

// Cache node storing key, value, and expiration timestamp
struct CacheNode {
    string key;
    string value;
    long long expireAt;
};

class LRUCache {
private:
    size_t capacity;
    list<CacheNode> cacheList;
    unordered_map<string, list<CacheNode>::iterator> cacheMap;

public:
    long long hits = 0;
    long long misses = 0;
    long long evicted = 0;

    explicit LRUCache(size_t cap) : capacity(cap) {}

    bool isExpired(const CacheNode& node, long long now) const {
        return node.expireAt != -1 && now >= node.expireAt;
    }

    // Insert or update a key-value pair in the LRU cache
    void put(long long now, const string& key, const string& value, long long ttl) {
        long long exp = (ttl == 0) ? -1 : (now + ttl);
        auto it = cacheMap.find(key);
        if (it != cacheMap.end()) {
            if (!isExpired(*it->second, now)) {
                it->second->value = value;
                it->second->expireAt = exp;
                cacheList.splice(cacheList.begin(), cacheList, it->second);
                return;
            } else {
                cacheList.erase(it->second);
                cacheMap.erase(it);
            }
        }
        // Bug: 满了直接踢队尾，没有先清理过期键
        if (cacheList.size() >= capacity) {
            auto last = cacheList.back();
            cacheMap.erase(last.key);
            cacheList.pop_back();
            evicted++;
        }
        cacheList.push_front({key, value, exp});
        cacheMap[key] = cacheList.begin();
    }

    // Retrieve value by key and update recency
    string get(long long now, const string& key) {
        auto it = cacheMap.find(key);
        if (it == cacheMap.end()) {
            misses++;
            return "NULL";
        }
        if (isExpired(*it->second, now)) {
            cacheList.erase(it->second);
            cacheMap.erase(it);
            misses++;
            return "NULL";
        }
        hits++;
        cacheList.splice(cacheList.begin(), cacheList, it->second);
        return it->second->value;
    }

    // 下面的几个操作我自己补的
    int doDel(long long t, string k) {
        if (cacheMap.count(k) == 0) return 0;
        auto it = cacheMap[k];
        if (isExpired(*it, t)) {
            cacheList.erase(it);
            cacheMap.erase(k);
            return 0;
        }
        cacheList.erase(it);
        cacheMap.erase(k);
        return 1;
    }

    long long getTtl(long long t, string k) {
        if (cacheMap.find(k) == cacheMap.end()) return -2;
        auto it = cacheMap[k];
        if (isExpired(*it, t)) {
            cacheList.erase(it);
            cacheMap.erase(k);
            return -2;
        }
        if (it->expireAt == -1) return -1;
        return it->expireAt - t;
    }

    int doTouch(long long t, string k) {
        // cout << "debug touch " << k << endl;
        auto it = cacheMap.find(k);
        if (it == cacheMap.end()) return 0;
        if (isExpired(*it->second, t)) {
            cacheList.erase(it->second);
            cacheMap.erase(it);
            return 0;
        }
        cacheList.splice(cacheList.begin(), cacheList, it->second);
        return 1;
    }

    void clearAllExp(long long t) {
        auto it = cacheList.begin();
        while (it != cacheList.end()) {
            if (isExpired(*it, t)) {
                cacheMap.erase(it->key);
                it = cacheList.erase(it);
            } else {
                it++;
            }
        }
    }

    void printStats(long long t) {
        clearAllExp(t);
        cout << cacheList.size() << " " << hits << " " << misses << " " << evicted << "\n";
    }

    void printDump(long long t) {
        clearAllExp(t);
        if (cacheList.size() == 0) {
            cout << "EMPTY" << "\n";
            return;
        }
        int cnt = 0;
        for (auto& x : cacheList) {
            if (cnt > 0) cout << " ";
            cout << x.key;
            cnt++;
        }
        cout << "\n";
    }
};

int main() {
    int c, q;
    cin >> c >> q;
    LRUCache lru(c);
    for (int i = 0; i < q; i++) {
        string cmd;
        long long ts;
        cin >> cmd >> ts;
        if (cmd == "PUT") {
            string k, v;
            long long ttl_val;
            cin >> k >> v >> ttl_val;
            lru.put(ts, k, v, ttl_val);
        } else if (cmd == "GET") {
            string k;
            cin >> k;
            cout << lru.get(ts, k) << "\n";
        } else if (cmd == "DEL") {
            string k;
            cin >> k;
            cout << lru.doDel(ts, k) << "\n";
        } else if (cmd == "TTL") {
            string k;
            cin >> k;
            cout << lru.getTtl(ts, k) << "\n";
        } else if (cmd == "TOUCH") {
            string k;
            cin >> k;
            cout << lru.doTouch(ts, k) << "\n";
        } else if (cmd == "STATS") {
            lru.printStats(ts);
        } else if (cmd == "DUMP") {
            lru.printDump(ts);
        }
    }
    return 0;
}
