#include <iostream>
#include <list>
#include <string>
#include <unordered_map>

using namespace std;

struct Entry {
    string k, v;
    long long exp; // -1表示不过期
};

int cap;
list<Entry> lru;
unordered_map<string, list<Entry>::iterator> mp;
long long hit_cnt = 0, miss_cnt = 0, evict_cnt = 0;

bool expired(const Entry& e, long long t) {
    return e.exp != -1 && t >= e.exp;
}

// 把当前时间已经过期的都清掉
void clean_expired(long long t) {
    for (auto it = lru.begin(); it != lru.end(); ) {
        if (expired(*it, t)) {
            mp.erase(it->k);
            it = lru.erase(it);
        } else {
            ++it;
        }
    }
}

void remove_key(const string& k) {
    auto it = mp.find(k);
    if (it != mp.end()) {
        lru.erase(it->second);
        mp.erase(it);
    }
}

int main() {
    ios::sync_with_stdio(false);
    cin.tie(nullptr);

    int q;
    if (!(cin >> cap >> q)) return 0;

    while (q--) {
        string op;
        long long t;
        cin >> op >> t;

        if (op == "PUT") {
            string k, v;
            long long ttl;
            cin >> k >> v >> ttl;
            long long exp = (ttl == 0) ? -1 : (t + ttl);

            auto it = mp.find(k);
            if (it != mp.end()) {
                if (expired(*it->second, t)) {
                    remove_key(k);
                } else {
                    it->second->v = v;
                    it->second->exp = exp;
                    lru.splice(lru.begin(), lru, it->second);
                    continue;
                }
            }

            if ((int)lru.size() >= cap) {
                clean_expired(t);
            }
            // 还是满的就踢掉队尾
            if ((int)lru.size() >= cap) {
                mp.erase(lru.back().k);
                lru.pop_back();
                evict_cnt++;
            }
            lru.push_front({k, v, exp});
            mp[k] = lru.begin();
        } else if (op == "GET") {
            string k;
            cin >> k;
            auto it = mp.find(k);
            if (it == mp.end() || expired(*it->second, t)) {
                if (it != mp.end()) remove_key(k);
                miss_cnt++;
                cout << "NULL\n";
            } else {
                hit_cnt++;
                lru.splice(lru.begin(), lru, it->second);
                cout << it->second->v << "\n";
            }
        } else if (op == "DEL") {
            string k;
            cin >> k;
            auto it = mp.find(k);
            if (it == mp.end() || expired(*it->second, t)) {
                if (it != mp.end()) remove_key(k);
                cout << "0\n";
            } else {
                remove_key(k);
                cout << "1\n";
            }
        } else if (op == "TTL") {
            string k;
            cin >> k;
            auto it = mp.find(k);
            if (it == mp.end() || expired(*it->second, t)) {
                if (it != mp.end()) remove_key(k);
                cout << "-2\n";
            } else if (it->second->exp == -1) {
                cout << "-1\n";
            } else {
                cout << (it->second->exp - t) << "\n";
            }
        } else if (op == "TOUCH") {
            string k;
            cin >> k;
            auto it = mp.find(k);
            if (it == mp.end() || expired(*it->second, t)) {
                if (it != mp.end()) remove_key(k);
                cout << "0\n";
            } else {
                lru.splice(lru.begin(), lru, it->second);
                cout << "1\n";
            }
        } else if (op == "STATS") {
            clean_expired(t);
            cout << lru.size() << " " << hit_cnt << " " << miss_cnt << " " << evict_cnt << "\n";
        } else if (op == "DUMP") {
            clean_expired(t);
            if (lru.empty()) {
                cout << "EMPTY\n";
            } else {
                for (auto it = lru.begin(); it != lru.end(); ++it) {
                    if (it != lru.begin()) cout << " ";
                    cout << it->k;
                }
                cout << "\n";
            }
        }
    }
    return 0;
}
