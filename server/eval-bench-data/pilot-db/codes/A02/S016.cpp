/* 
 * File:   lrucache.hpp
 * Author: Alexander Ponomarev
 *
 * Created on June 20, 2013, 5:09 PM
 * Adapted with TTL support for CLI cache simulator
 */

#include <unordered_map>
#include <list>
#include <cstddef>
#include <stdexcept>
#include <iostream>
#include <string>

namespace cache {

struct ttl_val_t {
	std::string val;
	long long expire_at;
};

template<typename key_t, typename value_t>
class lru_cache {
public:
	typedef typename std::pair<key_t, value_t> key_value_pair_t;
	typedef typename std::list<key_value_pair_t>::iterator list_iterator_t;

	lru_cache(size_t max_size) :
		_max_size(max_size), _evicted(0) {
	}
	
	void put(const key_t& key, const value_t& value, long long now) {
		auto it = _cache_items_map.find(key);
		if (it != _cache_items_map.end()) {
			bool exp = (it->second->second.expire_at != -1 && now >= it->second->second.expire_at);
			_cache_items_list.erase(it->second);
			_cache_items_map.erase(it);
			if (!exp) {
				_cache_items_list.push_front(key_value_pair_t(key, value));
				_cache_items_map[key] = _cache_items_list.begin();
				return;
			}
		}

		if (_cache_items_map.size() >= _max_size) {
			purge_expired(now);
		}

		_cache_items_list.push_front(key_value_pair_t(key, value));
		_cache_items_map[key] = _cache_items_list.begin();
		
		if (_cache_items_map.size() > _max_size) {
			auto last = _cache_items_list.end();
			last--;
			_cache_items_map.erase(last->first);
			_cache_items_list.pop_back();
			_evicted++;
		}
	}
	
	const value_t& get(const key_t& key, long long now) {
		auto it = _cache_items_map.find(key);
		if (it == _cache_items_map.end()) {
			throw std::range_error("There is no such key in cache");
		}
		if (it->second->second.expire_at != -1 && now >= it->second->second.expire_at) {
			_cache_items_list.erase(it->second);
			_cache_items_map.erase(it);
			throw std::range_error("Key expired");
		}
		_cache_items_list.splice(_cache_items_list.begin(), _cache_items_list, it->second);
		return it->second->second;
	}

	bool erase_key(const key_t& key, long long now) {
		auto it = _cache_items_map.find(key);
		if (it == _cache_items_map.end()) {
			return false;
		}
		bool exp = (it->second->second.expire_at != -1 && now >= it->second->second.expire_at);
		_cache_items_list.erase(it->second);
		_cache_items_map.erase(it);
		return !exp;
	}

	long long get_ttl(const key_t& key, long long now) {
		auto it = _cache_items_map.find(key);
		if (it == _cache_items_map.end()) {
			return -2;
		}
		if (it->second->second.expire_at != -1 && now >= it->second->second.expire_at) {
			_cache_items_list.erase(it->second);
			_cache_items_map.erase(it);
			return -2;
		}
		if (it->second->second.expire_at == -1) {
			return -1;
		}
		return it->second->second.expire_at - now;
	}

	bool touch(const key_t& key, long long now) {
		auto it = _cache_items_map.find(key);
		if (it == _cache_items_map.end()) {
			return false;
		}
		if (it->second->second.expire_at != -1 && now >= it->second->second.expire_at) {
			_cache_items_list.erase(it->second);
			_cache_items_map.erase(it);
			return false;
		}
		_cache_items_list.splice(_cache_items_list.begin(), _cache_items_list, it->second);
		return true;
	}

	void purge_expired(long long now) {
		auto it = _cache_items_list.begin();
		while (it != _cache_items_list.end()) {
			if (it->second.expire_at != -1 && now >= it->second.expire_at) {
				_cache_items_map.erase(it->first);
				it = _cache_items_list.erase(it);
			} else {
				++it;
			}
		}
	}

	void dump(long long now) {
		purge_expired(now);
		if (_cache_items_list.empty()) {
			std::cout << "EMPTY\n";
			return;
		}
		for (auto it = _cache_items_list.begin(); it != _cache_items_list.end(); ++it) {
			if (it != _cache_items_list.begin()) {
				std::cout << " ";
			}
			std::cout << it->first;
		}
		std::cout << "\n";
	}
	
	bool exists(const key_t& key) const {
		return _cache_items_map.find(key) != _cache_items_map.end();
	}
	
	size_t size() const {
		return _cache_items_map.size();
	}

	size_t evicted() const {
		return _evicted;
	}
	
private:
	std::list<key_value_pair_t> _cache_items_list;
	std::unordered_map<key_t, list_iterator_t> _cache_items_map;
	size_t _max_size;
	size_t _evicted;
};

} // namespace cache

int main() {
	size_t c;
	int q;
	if (!(std::cin >> c >> q)) {
		return 0;
	}
	cache::lru_cache<std::string, cache::ttl_val_t> lru(c);
	long long hits = 0, misses = 0;

	for (int i = 0; i < q; ++i) {
		std::string op;
		long long ts;
		std::cin >> op >> ts;
		if (op == "PUT") {
			std::string k, v;
			long long ttl;
			std::cin >> k >> v >> ttl;
			cache::ttl_val_t tv;
			tv.val = v;
			tv.expire_at = (ttl == 0) ? -1 : (ts + ttl);
			lru.put(k, tv, ts);
		} else if (op == "GET") {
			std::string k;
			std::cin >> k;
			try {
				const auto& r = lru.get(k, ts);
				hits++;
				std::cout << r.val << "\n";
			} catch (const std::range_error&) {
				misses++;
				std::cout << "NULL\n";
			}
		} else if (op == "DEL") {
			std::string k;
			std::cin >> k;
			std::cout << (lru.erase_key(k, ts) ? 1 : 0) << "\n";
		} else if (op == "TTL") {
			std::string k;
			std::cin >> k;
			std::cout << lru.get_ttl(k, ts) << "\n";
		} else if (op == "TOUCH") {
			std::string k;
			std::cin >> k;
			std::cout << (lru.touch(k, ts) ? 1 : 0) << "\n";
		} else if (op == "STATS") {
			lru.purge_expired(ts);
			std::cout << lru.size() << " " << hits << " " << misses << " " << lru.evicted() << "\n";
		} else if (op == "DUMP") {
			lru.dump(ts);
		}
	}
	return 0;
}
