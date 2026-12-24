#include <bits/stdc++.h>
using namespace std;
const double PI = acos(-1.0);
const long long mod = (long long)1e9 + 7;
void solve() {
  int n, m;
  cin >> n >> m;
  vector<int> arr(m);
  for (int i = 0; i < arr.size(); i++) cin >> arr[i];
  ;
  long long cnt = 0;
  for (int i = 0; i < m; i++) {
    for (int k = i - 1; k >= 0; k--) {
      if (arr[i] > arr[k]) cnt++;
    }
  }
  cout << cnt << '\n';
}
int main() {
  ios_base::sync_with_stdio(false);
  cin.tie(NULL);
  cout.tie(0);
  int t = 1;
  cin >> t;
  while (t--) solve();
}
