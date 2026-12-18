#include <iostream>
#include <unordered_map>

int main() {
    int size, goal;
    std::cin >> size >> goal;
    std::unordered_map<int, int> index;
    for (int position = 0; position < size; ++position) {
        int current;
        std::cin >> current;
        index[current] = position;
        const auto found = index.find(goal - current);
        if (found != index.end()) {
            std::cout << found->second << ' ' << position << '\n';
            return 0;
        }
    }
    std::cout << "-1 -1\n";
}
