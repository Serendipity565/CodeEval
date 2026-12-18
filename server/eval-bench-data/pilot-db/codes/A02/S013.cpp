#include <iostream>
#include <vector>
#include <string>
#include <algorithm>
using namespace std;

struct Item {
    string key;
    string val;
    long long expire;
    int last_used;
};

vector<Item> arr;
int C, Q;
int timer_cnt = 0;
int hits = 0, misses = 0, evicted = 0;

// 清理过期元素
void clean_all(long long now) {
    vector<Item> tmp;
    for (int i = 0; i < (int)arr.size(); i++) {
        if (arr[i].expire != -1 && now >= arr[i].expire) {
            continue;
        }
        tmp.push_back(arr[i]);
    }
    arr = tmp;
}

// 找一下key在数组里的下标
int find_key(string k) {
    for (int i = 0; i < (int)arr.size(); i++) {
        if (arr[i].key == k) {
            return i;
        }
    }
    return -1;
}

bool cmp_item(const Item& a, const Item& b) {
    return a.last_used > b.last_used;
}

int main() {
    cin >> C >> Q;
    for (int step = 0; step < Q; step++) {
        string op;
        long long ts;
        cin >> op >> ts;

        if (op == "PUT") {
            string k, v;
            long long ttl;
            cin >> k >> v >> ttl;
            long long exp = -1;
            if (ttl > 0) {
                exp = ts + ttl;
            }

            int idx = find_key(k);
            if (idx != -1) {
                if (arr[idx].expire != -1 && ts >= arr[idx].expire) {
                    arr.erase(arr.begin() + idx);
                    idx = -1;
                }
            }

            if (idx != -1) {
                arr[idx].val = v;
                arr[idx].expire = exp;
                arr[idx].last_used = ++timer_cnt;
            } else {
                if ((int)arr.size() >= C) {
                    clean_all(ts);
                }
                if ((int)arr.size() >= C) {
                    // 找最久没用的踢掉
                    int min_i = 0;
                    for (int i = 1; i < (int)arr.size(); i++) {
                        if (arr[i].last_used < arr[min_i].last_used) {
                            min_i = i;
                        }
                    }
                    arr.erase(arr.begin() + min_i);
                    evicted++;
                }
                Item it;
                it.key = k;
                it.val = v;
                it.expire = exp;
                it.last_used = ++timer_cnt;
                arr.push_back(it);
            }
        } else if (op == "GET") {
            string k;
            cin >> k;
            int idx = find_key(k);
            if (idx == -1) {
                misses++;
                cout << "NULL" << endl;
            } else if (arr[idx].expire != -1 && ts >= arr[idx].expire) {
                arr.erase(arr.begin() + idx);
                misses++;
                cout << "NULL" << endl;
            } else {
                hits++;
                arr[idx].last_used = ++timer_cnt;
                cout << arr[idx].val << endl;
            }
        } else if (op == "DEL") {
            string k;
            cin >> k;
            int idx = find_key(k);
            if (idx == -1) {
                cout << 0 << endl;
            } else if (arr[idx].expire != -1 && ts >= arr[idx].expire) {
                arr.erase(arr.begin() + idx);
                cout << 0 << endl;
            } else {
                arr.erase(arr.begin() + idx);
                cout << 1 << endl;
            }
        } else if (op == "TTL") {
            string k;
            cin >> k;
            int idx = find_key(k);
            if (idx == -1) {
                cout << -2 << endl;
            } else if (arr[idx].expire != -1 && ts >= arr[idx].expire) {
                arr.erase(arr.begin() + idx);
                cout << -2 << endl;
            } else {
                if (arr[idx].expire == -1) {
                    cout << -1 << endl;
                } else {
                    cout << arr[idx].expire - ts << endl;
                }
            }
        } else if (op == "TOUCH") {
            string k;
            cin >> k;
            int idx = find_key(k);
            if (idx == -1) {
                cout << 0 << endl;
            } else if (arr[idx].expire != -1 && ts >= arr[idx].expire) {
                arr.erase(arr.begin() + idx);
                cout << 0 << endl;
            } else {
                arr[idx].last_used = ++timer_cnt;
                cout << 1 << endl;
            }
        } else if (op == "STATS") {
            clean_all(ts);
            cout << arr.size() << " " << hits << " " << misses << " " << evicted << endl;
        } else if (op == "DUMP") {
            clean_all(ts);
            if (arr.empty()) {
                cout << "EMPTY" << endl;
            } else {
                // 按最近使用时间排个序输出
                vector<Item> cp = arr;
                sort(cp.begin(), cp.end(), cmp_item);
                for (int i = 0; i < (int)cp.size(); i++) {
                    if (i > 0) cout << " ";
                    cout << cp[i].key;
                }
                cout << endl;
            }
        }
    }
    return 0;
}
