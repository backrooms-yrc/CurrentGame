#include "gdext/currentgame_node.hpp"
#include <godot_cpp/core/class_db.hpp>

namespace godot {

CurrentGameNode::CurrentGameNode() {
    client_.instantiate();
}

void CurrentGameNode::_bind_methods() {
    ClassDB::bind_method(D_METHOD("get_client"), &CurrentGameNode::get_client);
}

void CurrentGameNode::_process(double /*delta*/) {
    if (client_.is_valid()) {
        client_->poll();
    }
}

Ref<CurrentGameClient> CurrentGameNode::get_client() const {
    return client_;
}

} // namespace godot
