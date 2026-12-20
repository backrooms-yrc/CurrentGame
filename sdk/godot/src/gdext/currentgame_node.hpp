#pragma once
#include "gdext/currentgame_client.hpp"
#include <godot_cpp/classes/node.hpp>

namespace godot {

/**
 * Convenience Node that owns a CurrentGameClient and calls poll() automatically every frame.
 */
class CurrentGameNode : public Node {
    GDCLASS(CurrentGameNode, Node)

protected:
    static void _bind_methods();

public:
    CurrentGameNode();
    void _process(double delta) override;
    Ref<CurrentGameClient> get_client() const;

private:
    Ref<CurrentGameClient> client_;
};

} // namespace godot
