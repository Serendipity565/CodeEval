#include <iostream>
#include <unordered_map>
using namespace std;

int main() {
    int n, target;
    if (!(cin >> n >> target)) return 0;
    unordered_map<int, int> seen;
    for (int i = 0; i < n; ++i) {
        int value;
        cin >> value;
        auto match = seen.find(target - value);
        if (match != seen.end()) {
            cout << match->second << ' ' << i << '\n';
            return 0;
        }
        seen[value] = i;
    }
    cout << -1 << ' ' << -1 << '\n';
}
