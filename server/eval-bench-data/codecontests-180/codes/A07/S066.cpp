#include <bits/stdc++.h>
using namespace std;
long long power(long long a, long long b, long long c) {
  long long res = 1;
  while (b) {
    if (b % 2) {
      res = (res * a) % c;
      b--;
    } else {
      a = (a * a) % c;
      b /= 2;
    }
  }
  return (res % c + c) % c;
}
long long modinv(long long n, long long p) { return power(n, p - 2, p); }
void solve() {
  long long n, k = 2;
  string s;
  cin >> s;
  n = s.size();
  map<long long, long long> m;
  map<long long, std::vector<long long> > ind;
  std::vector<pair<long long, long long> > vv;
  std::vector<long long> v(n);
  for (long long i = 0; i < n; i++) {
    long long a = s[i] - 'a' + 1;
    v[i] = a;
    m[a]++;
    ind[a].push_back(i);
  }
  std::vector<long long> ans(n, 0);
  long long prev = 1;
  for (auto it : m) {
    vv.push_back({it.second, it.first});
  }
  sort(vv.begin(), vv.end(), greater<pair<long long, long long> >());
  long long temp = 1;
  for (auto i : vv) {
    for (auto it : ind[i.second]) {
      ans[it] = temp++;
      if (temp == k + 1) break;
    }
    temp--;
    temp %= k;
    temp++;
  }
  long long x = 0;
  for (auto i : ans) {
    if (i == 2) x++;
  }
  cout << x;
  cout << "\n";
}
signed main() {
  ios_base::sync_with_stdio(false);
  cin.tie(NULL);
  cout.tie(NULL);
  long long t = 1;
  cin >> t;
  for (long long i = 1; i <= t; i++) {
    solve();
  }
  return 0;
}
