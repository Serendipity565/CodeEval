#include <iostream>
#include <vector>

int main() {
    int count, sum;
    std::cin >> count >> sum;
    std::vector<int> numbers(count);
    for (int &number : numbers) std::cin >> number;

    // 先固定右端点，再从近到远查找左端点。
    for (int right = 1; right < count; ++right) {
        for (int left = right - 1; left >= 0; --left) {
            if (numbers[left] + numbers[right] != sum) continue;
            std::cout << left << " " << right << std::endl;
            return 0;
        }
    }
    std::cout << "-1 -1" << std::endl;
}
