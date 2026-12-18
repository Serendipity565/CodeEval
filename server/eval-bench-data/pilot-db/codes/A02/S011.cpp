#include <iostream>
#include <string>
#include <unordered_map>
#include <vector>

using namespace std;

struct Node {
    string k, v;
    long long ex;
    Node *pr, *nx;
    Node() : ex(-1), pr(nullptr), nx(nullptr) {}
    Node(const string& kk, const string& vv, long long e)
        : k(kk), v(vv), ex(e), pr(nullptr), nx(nullptr) {}
};

Node *hd, *tl;
unordered_map<string, Node*> pos;
int cap, sz = 0;
long long hit = 0, miss = 0, evc = 0;

inline bool isExp(Node* p, long long t) {
    return p->ex != -1 && t >= p->ex;
}

inline void unlinkNode(Node* p) {
    p->pr->nx = p->nx;
    p->nx->pr = p->pr;
}

inline void pushHead(Node* p) {
    p->nx = hd->nx;
    p->pr = hd;
    hd->nx->pr = p;
    hd->nx = p;
}

inline void delNode(Node* p) {
    unlinkNode(p);
    pos.erase(p->k);
    delete p;
    --sz;
}

void sweep(long long t) {
    Node* cur = hd->nx;
    while (cur != tl) {
        Node* nxt = cur->nx;
        if (isExp(cur, t)) {
            delNode(cur);
        }
        cur = nxt;
    }
}

int main() {
    ios::sync_with_stdio(false);
    cin.tie(nullptr);

    int q;
    if (!(cin >> cap >> q)) return 0;

    hd = new Node();
    tl = new Node();
    hd->nx = tl;
    tl->pr = hd;

    string op, k, v;
    long long t, ttl;
    while (q--) {
        cin >> op >> t;
        if (op == "PUT") {
            cin >> k >> v >> ttl;
            long long ex = ttl == 0 ? -1 : t + ttl;
            auto it = pos.find(k);
            if (it != pos.end()) {
                Node* p = it->second;
                if (isExp(p, t)) {
                    delNode(p);
                } else {
                    p->v = v;
                    p->ex = ex;
                    unlinkNode(p);
                    pushHead(p);
                    continue;
                }
            }
            if (sz >= cap) sweep(t);
            if (sz >= cap && tl->pr != hd) {
                delNode(tl->pr);
                ++evc;
            }
            Node* np = new Node(k, v, ex);
            pushHead(np);
            pos[k] = np;
            ++sz;
        } else if (op == "GET") {
            cin >> k;
            auto it = pos.find(k);
            if (it == pos.end()) {
                ++miss;
                cout << "NULL\n";
            } else if (isExp(it->second, t)) {
                delNode(it->second);
                ++miss;
                cout << "NULL\n";
            } else {
                Node* p = it->second;
                unlinkNode(p);
                pushHead(p);
                ++hit;
                cout << p->v << '\n';
            }
        } else if (op == "DEL") {
            cin >> k;
            auto it = pos.find(k);
            if (it == pos.end()) {
                cout << 0 << '\n';
            } else if (isExp(it->second, t)) {
                delNode(it->second);
                cout << 0 << '\n';
            } else {
                delNode(it->second);
                cout << 1 << '\n';
            }
        } else if (op == "TTL") {
            cin >> k;
            auto it = pos.find(k);
            if (it == pos.end()) {
                cout << -2 << '\n';
            } else if (isExp(it->second, t)) {
                delNode(it->second);
                cout << -2 << '\n';
            } else {
                Node* p = it->second;
                if (p->ex == -1) cout << -1 << '\n';
                else cout << (p->ex - t) << '\n';
            }
        } else if (op == "TOUCH") {
            cin >> k;
            auto it = pos.find(k);
            if (it == pos.end()) {
                cout << 0 << '\n';
            } else if (isExp(it->second, t)) {
                delNode(it->second);
                cout << 0 << '\n';
            } else {
                Node* p = it->second;
                unlinkNode(p);
                pushHead(p);
                cout << 1 << '\n';
            }
        } else if (op == "STATS") {
            sweep(t);
            cout << sz << ' ' << hit << ' ' << miss << ' ' << evc << '\n';
        } else if (op == "DUMP") {
            sweep(t);
            if (sz == 0) {
                cout << "EMPTY\n";
            } else {
                Node* cur = hd->nx;
                while (cur != tl) {
                    if (cur != hd->nx) cout << ' ';
                    cout << cur->k;
                    cur = cur->nx;
                }
                cout << '\n';
            }
        }
    }

    Node* cur = hd;
    while (cur) {
        Node* nxt = cur->nx;
        delete cur;
        cur = nxt;
    }
    return 0;
}
