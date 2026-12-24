#include <bits/stdc++.h>
using namespace std;
int main() {
  int t;
  cin >> t;
  while (t--) {
    string s;
    cin >> s;
    unordered_map<char, int> map;
    for (auto it = s.begin(); it != s.end(); it++) {
      if (map.find(*it) == map.end()) {
        map[*it] = 1;
      } else {
        map[*it]++;
      }
    }
    int distinct = map.size();
    int total = s.size();
    float k = 0;
    if (distinct * 2 == total) {
      k = distinct;
    } else if (distinct * 2 < total) {
      if (distinct == 1) {
        k = 1;
      } else {
        k = 0;
        unordered_map<char, int> temp;
        for (auto it = s.begin(); it != s.end(); it++) {
          if (temp.find(*it) == temp.end()) {
            temp[*it] = 1;
          } else {
            if (temp[*it] == 1) {
              temp[*it]++;
              k++;
            }
          }
        }
        int x = 0;
        for (const auto& [key, values] : temp) {
          if (temp[key] == 1) {
            x++;
          }
        }
        if (x % 2 == 1) {
          x--;
        }
        k += x / 2;
      }
    } else {
      k = total / 2;
    }
    cout << k << "\n";
  }
}
