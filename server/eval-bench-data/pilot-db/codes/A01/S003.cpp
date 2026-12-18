#include <iostream>
#include <map>
#include <utility>
#include <vector>

std::pair<int, int> locatePair(const std::vector<int>& data, int goal) {
    std::map<int, int> positions;
    for (int end = 0; end < static_cast<int>(data.size()); ++end) {
        const int missing = goal - data[end];
        if (positions.count(missing) != 0) {
            return {positions.at(missing), end};
        }
        positions[data[end]] = end;
    }
    return {-1, -1};
}

int main() {
    int length, goal;
    std::cin >> length >> goal;
    std::vector<int> data(length);
    for (auto& item : data) std::cin >> item;
    const auto answer = locatePair(data, goal);
    std::cout << answer.first << ' ' << answer.second << '\n';
}
