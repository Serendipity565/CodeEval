#include <iostream>
#include <vector>

int main() {
    int n, target;
    std::cin >> n >> target;
    std::vector<int> values(n);
    for (int i = 0; i < n; ++i) std::cin >> values[i];
    for (int j = 1; j < n; ++j) {
        int i = j - 1;
        while (i >= 0) {
            if (values[i] + values[j] == target) {
                std::cout << i << " " << j << "\n";
                return 0;
            }
            --i;
        }
    }
    return 0;
}
